package advancedcustom

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relay/requestplugin"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/tidwall/gjson"
)

var errConversion = errors.New("提供商插件响应转换失败")
var errReadResponse = errors.New("读取提供商响应失败")

type providerConverter struct {
	plugin       *jsplugin.LoadedPlugin
	path, origin string
	format       types.RelayFormat
	stream       bool
	config       map[string]any
	state        []byte
}

// 只暴露渠道源站。路径、查询参数和用户信息都可能含上游凭据。
func newProviderConverter(plugin *jsplugin.LoadedPlugin, path string, info *relaycommon.RelayInfo) *providerConverter {
	v := &providerConverter{
		plugin: plugin, path: path, format: info.RelayFormat,
		stream: info.IsStream, config: info.ChannelSetting.PluginConfig,
	}
	if base, err := url.Parse(info.ChannelBaseUrl); err == nil && base.Host != "" {
		v.origin = base.Scheme + "://" + base.Host
	}
	return v
}

// 执行错误与脚本显式报告的上游错误分开。脚本消息、类型和错误码均不作为公开诊断。
func (v *providerConverter) call(ctx context.Context, hook string, input map[string]any, status int) (map[string]any, int, error) {
	config, err := v.plugin.ChannelConfigFor(v.config)
	if err != nil {
		return nil, 0, errConversion
	}
	var state any
	if len(v.state) != 0 && common.Unmarshal(v.state, &state) != nil {
		return nil, 0, errConversion
	}
	args := map[string]any{
		"path": v.path, "baseUrl": v.origin, "stream": v.stream,
		"config": config, "state": state,
	}
	raw, err := v.plugin.Engine.CallIsolated(ctx, hook, args, input)
	result, ok := raw.(map[string]any)
	if err != nil || !ok {
		return nil, 0, errConversion
	}
	value, reported := result["error"]
	if !reported {
		return result, 0, nil
	}
	detail, ok := value.(map[string]any)
	msg, _ := detail["message"].(string)
	if !ok || len(result) != 1 || strings.TrimSpace(msg) == "" {
		return nil, 0, errConversion
	}
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	for k, field := range detail {
		switch k {
		case "status":
			code, ok := field.(int64)
			if !ok || code < 400 || code > 599 {
				return nil, 0, errConversion
			}
			status = int(code)
		case "message", "code", "type":
			if _, ok := field.(string); !ok {
				return nil, 0, errConversion
			}
		default:
			return nil, 0, errConversion
		}
	}
	return nil, status, nil
}

func (v *providerConverter) failure(ctx context.Context, hook string) *types.NewAPIError {
	logger.LogWarn(ctx, fmt.Sprintf("提供商插件转换失败 plugin=%s version=%s stage=%s", v.plugin.Meta.Key, v.plugin.Meta.Version, hook))
	return requestplugin.ResponseFailure()
}

func responseLimit() int64 {
	mb := constant.MaxRequestBodyMB
	if mb <= 0 {
		mb = 128
	}
	return int64(mb) << 20
}

// 原生响应中可识别的累计用量必须由同一批转换结果携带。私有格式的用量仍由插件映射。
// 只比较计数，不把上游私有字段复制到客户端，也不跨帧相加。
type nativeCounters map[string]*nativeCounter

type nativeCounter struct {
	raw     string
	matched bool
}

func (expected nativeCounters) complete() bool {
	for _, counter := range expected {
		if !counter.matched {
			return false
		}
	}
	return true
}

func (v *providerConverter) nativeUsage(input string) nativeCounters {
	if !strings.Contains(input, "usage") || !gjson.Valid(input) {
		return nil
	}
	root := gjson.Parse(input)
	kind := root.Get("type").String()
	path := "usage"
	switch v.format {
	case types.RelayFormatOpenAI:
		if !root.Get("choices").IsArray() {
			return nil
		}
	case types.RelayFormatRerank, types.RelayFormatEmbedding:
	case types.RelayFormatGemini:
		path = "usageMetadata"
	case types.RelayFormatClaude:
		if kind == "message_start" {
			path = "message.usage"
		} else if kind != "message" && kind != "message_delta" {
			return nil
		}
	case types.RelayFormatOpenAIResponses, types.RelayFormatOpenAIResponsesCompaction:
		if strings.HasPrefix(kind, "response.") {
			path = "response.usage"
		}
	default:
		return nil
	}
	usage := root.Get(path)
	if !usage.IsObject() {
		return nil
	}
	expected := nativeCounters{}
	usage.ForEach(func(k, value gjson.Result) bool {
		key := k.String()
		switch key {
		case "prompt_tokens", "completion_tokens", "total_tokens", "input_tokens", "output_tokens",
			"cache_creation_input_tokens", "cache_read_input_tokens", "prompt_cache_hit_tokens",
			"promptTokenCount", "toolUsePromptTokenCount", "candidatesTokenCount", "totalTokenCount", "thoughtsTokenCount", "cachedContentTokenCount":
			if value.Type == gjson.Number {
				expected[strings.ToLower(path+"."+key)] = &nativeCounter{raw: value.Raw}
			}
		}
		return true
	})
	return expected
}

// 拒绝脚本写入宿主内部的用量来源和结算快照。仅检查协议的用量位置，不检查用户文本。
func (expected nativeCounters) check(obj gjson.Result, prefix string) bool {
	valid := true
	seen := make(map[string]bool)
	obj.ForEach(func(k, value gjson.Result) bool {
		key := strings.ToLower(k.String())
		if prefix == "" {
			switch key {
			case "response", "message":
				valid = !seen[key] && (!value.IsObject() || expected.check(value, key+"."))
				seen[key] = true
				return valid
			case "error":
				valid = value.Type == gjson.Null
				return valid
			}
		}
		if key != "usage" && key != "usagemetadata" {
			return true
		}
		if seen[key] || (value.Type != gjson.Null && !value.IsObject()) {
			valid = false
			return false
		}
		seen[key] = true
		value.ForEach(func(field, count gjson.Result) bool {
			name := strings.ToLower(field.String())
			switch name {
			case "billing_usage", "usage_source", "usage_semantic":
				valid = false
				return false
			}
			path := prefix + key + "." + name
			if seen[path] {
				valid = false
				return false
			}
			seen[path] = true
			if counter := expected[path]; counter != nil {
				valid = count.Raw == counter.raw
				counter.matched = valid
			}
			return valid
		})
		return valid
	})
	return valid
}

// 文本返回值是已编码的 JSON，保留其中的大整数。只接受宿主可解析的单个对象。
func convertedObject(value any, limit int64, expected nativeCounters) ([]byte, error) {
	var body []byte
	switch data := value.(type) {
	case string:
		body = bytes.TrimSpace([]byte(data))
	case map[string]any:
		var err error
		body, err = common.Marshal(data)
		if err != nil {
			return nil, errConversion
		}
	default:
		return nil, errConversion
	}
	if len(body) == 0 || int64(len(body)) > limit || body[0] != '{' || !utf8.Valid(body) || !gjson.ValidBytes(body) {
		return nil, errConversion
	}
	// 宿主按单行 data 解析事件。合法 JSON 中原始换行只可能在字符串外。
	if bytes.ContainsAny(body, "\r\n") {
		body = bytes.ReplaceAll(body, []byte("\r"), nil)
		body = bytes.ReplaceAll(body, []byte("\n"), nil)
	}
	if !expected.check(gjson.ParseBytes(body), "") {
		return nil, errConversion
	}
	return body, nil
}

func convertedBody(result map[string]any, expected nativeCounters) ([]byte, error) {
	for key, field := range result {
		switch key {
		case "body":
		case "contentType":
			text, ok := field.(string)
			kind, _, err := mime.ParseMediaType(text)
			if !ok || err != nil || (kind != "application/json" && !strings.HasSuffix(kind, "+json")) {
				return nil, errConversion
			}
		default:
			return nil, errConversion
		}
	}
	body, err := convertedObject(result["body"], responseLimit(), expected)
	if err != nil || !expected.complete() {
		return nil, errConversion
	}
	return body, nil
}

// 重建响应，避免沿用上游的压缩、长度、重定向、缓存或认证信息。
func jsonResponse(status int, body []byte) *http.Response {
	if status != http.StatusOK {
		body = []byte(`{"error":{"message":"上游服务返回错误","type":"server_error","code":"upstream_error"}}`)
	}
	return &http.Response{
		StatusCode:    status,
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:        http.Header{"Content-Type": {"application/json"}},
		ContentLength: int64(len(body)),
		Body:          io.NopCloser(bytes.NewReader(body)),
	}
}

func (v *providerConverter) convertResponse(ctx context.Context, resp *http.Response) (*http.Response, error) {
	defer resp.Body.Close()
	status := resp.StatusCode
	success := status >= 200 && status < 300
	limit := responseLimit()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		if !success {
			return jsonResponse(status, nil), nil
		}
		return nil, types.NewErrorWithStatusCode(errReadResponse, types.ErrorCodeReadResponseBodyFailed, http.StatusBadGateway)
	}
	headers := map[string]string{}
	for _, name := range []string{"Content-Type", "Retry-After"} {
		if text := resp.Header.Get(name); text != "" {
			headers[name] = text
		}
	}
	input := map[string]any{"status": status, "headers": headers}
	kind, _, _ := mime.ParseMediaType(headers["Content-Type"])
	if utf8.Valid(body) && (kind == "" || strings.HasPrefix(kind, "text/") || strings.HasSuffix(kind, "+json") || strings.HasSuffix(kind, "+xml") || kind == "application/json" || kind == "application/xml" || kind == "application/x-ndjson" || kind == "application/x-www-form-urlencoded") {
		input["body"] = string(body)
	} else {
		input["bodyBase64"] = base64.StdEncoding.EncodeToString(body)
	}
	original, _ := input["body"].(string)
	result, code, err := v.call(ctx, "convertResponse", input, status)
	if code != 0 {
		return jsonResponse(code, nil), nil
	}
	if err != nil {
		failure := v.failure(ctx, "convertResponse")
		if success {
			return nil, failure
		}
	}
	// 上游失败不能被空返回、异常或错误的成功结果覆盖。
	if !success {
		return jsonResponse(status, nil), nil
	}
	converted, err := convertedBody(result, v.nativeUsage(original))
	if err != nil {
		return nil, v.failure(ctx, "convertResponse")
	}
	return jsonResponse(http.StatusOK, converted), nil
}

// ConvertModelListResponse 只处理显式声明转换的模型列表，认证和模型 ID 校验仍由宿主负责。
func ConvertModelListResponse(ctx context.Context, plugin *jsplugin.LoadedPlugin, info *relaycommon.RelayInfo, resp *http.Response) (*http.Response, error) {
	return newProviderConverter(plugin, info.RequestURLPath, info).convertResponse(ctx, resp)
}
