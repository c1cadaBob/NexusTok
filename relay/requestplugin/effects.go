package requestplugin

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/MoeForge/moego/regexp"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	"github.com/c1cadaBob/NexusTok/pkg/requestpatch"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/reasoning"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type callState struct {
	info         *relaycommon.RelayInfo
	body         []byte
	headers      http.Header
	model, group string
	format       types.RelayFormat
	effort       string
	override     bool
	checkOnly    bool
}

var rejectionCode = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)

func (s *callState) run(c *gin.Context, stage string, b binding) *types.NewAPIError {
	rejectedByRule, err := s.invoke(c, stage, b)
	if err != nil {
		logger.LogWarn(c, fmt.Sprintf("请求插件执行失败 plugin=%s version=%s stage=%s optional=%t", b.plugin.Meta.Key, b.plugin.Meta.Version, stage, b.plugin.Meta.Optional))
		if stage != "prepareRequest" && b.plugin.Meta.Optional {
			return nil
		}
		return failure()
	}
	if rejectedByRule != "" {
		return types.NewErrorWithStatusCode(fmt.Errorf("请求被策略拒绝（%s）", rejectedByRule), rejected, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	return nil
}

func (s *callState) invoke(c *gin.Context, stage string, b binding) (string, error) {
	path := common.NormalizeRelayPath(c.Request.URL.Path)
	ctx := map[string]any{"stage": stage, "format": string(s.format), "model": s.model, "path": path, "attempt": 0, "group": s.group, "instance": map[string]any{"id": b.ID, "name": b.Name}}
	var body map[string]any
	if err := common.Unmarshal(s.body, &body); err != nil || body == nil {
		return "", errors.New("需要 JSON 对象")
	}
	index := 0
	maskBody(body, &index)
	req := map[string]any{"body": body}
	headers := map[string]string{}
	for k := range s.headers {
		headers[k] = s.headers.Get(k)
	}
	req["headers"] = headers
	protectedName := ""
	if s.info != nil {
		info := s.info
		ctx["channel"] = map[string]any{"type": info.ChannelType, "id": info.ChannelId}
		ctx["attempt"] = info.RetryIndex
		ctx["upstreamModel"] = info.UpstreamModelName
		if r, ok := info.ChannelOtherSettings.AdvancedCustom.MatchPathForModel(path, info.OriginModelName); ok {
			if r.Auth != nil {
				protectedName = strings.TrimSpace(r.Auth.Name)
			}
			if stage == "prepareRequest" {
				req["path"] = path
				req["upstreamPath"] = r.UpstreamPath
				req["stream"] = info.IsStream
				req["model"] = info.UpstreamModelName
			}
		}
	}
	if stage == "prepareRequest" {
		config, err := b.plugin.ChannelConfigFor(s.info.ChannelSetting.PluginConfig)
		if err != nil {
			return "", err
		}
		ctx["config"] = config
	} else {
		data, err := b.plugin.ValidateConfig(b.Config)
		if err != nil {
			return "", err
		}
		var config map[string]any
		if err = common.Unmarshal(data, &config); err != nil {
			return "", err
		}
		ctx["config"] = config
	}
	raw, err := b.plugin.Engine.CallIsolated(c.Request.Context(), stage, ctx, req)
	if err != nil {
		return "", err
	}
	if stage == "prepareRequest" && raw == nil {
		return "", nil
	}
	result, ok := raw.(map[string]any)
	if !ok {
		return "", errors.New("返回值必须为对象")
	}
	if stage == "prepareRequest" {
		for name := range result {
			if name != "effects" {
				return "", errors.New("不支持的准备请求结果")
			}
		}
	} else {
		action, _ := result["action"].(string)
		if action == "reject" {
			code, _ := result["code"].(string)
			if !rejectionCode.MatchString(code) {
				return "", errors.New("拒绝码无效")
			}
			return code, nil
		}
		if action != "continue" {
			return "", errors.New("缺少处理结果")
		}
	}
	rawEffects, exists := result["effects"]
	if !exists {
		return "", nil
	}
	if _, ok := rawEffects.([]any); !ok {
		return "", errors.New("效果必须为数组")
	}
	data, err := common.Marshal(rawEffects)
	if err != nil || len(data) > 1<<20 {
		return "", errors.New("效果超过限制")
	}
	var allowed []string
	switch stage {
	case "ingress":
		allowed = []string{requestpatch.EffectJSONPatch}
	case "request":
		if !s.checkOnly {
			allowed = []string{requestpatch.EffectReasoningSet}
		}
	case "outbound", "prepareRequest":
		allowed = []string{requestpatch.EffectJSONPatch, requestpatch.EffectHeaderPatch}
	}
	effects, err := requestpatch.DecodeEffects(data, allowed...)
	if err != nil || len(effects) == 0 {
		return "", err
	}
	if stage == "request" {
		effort, override := s.effort, s.override
		for _, e := range effects {
			value, err := reasoning.ParseEffort(e.Effort)
			if err != nil || value == "" {
				return "", errors.New("推理强度无效")
			}
			if effort == "" || e.Override {
				effort, override = string(value), e.Override
			}
		}
		s.effort, s.override = effort, override
		return "", nil
	}
	for _, e := range effects {
		for _, op := range e.Ops {
			if bytes.Contains(op.Value, []byte("[media:")) {
				return "", errors.New("不能回写媒体占位符")
			}
		}
	}
	next, h, err := requestpatch.Apply(s.body, s.headers, effects, func(name string) bool {
		lower := strings.ToLower(name)
		return strings.EqualFold(name, protectedName) || strings.Contains(lower, "key") || strings.Contains(lower, "auth") || strings.Contains(lower, "token") || strings.Contains(lower, "cookie") || strings.Contains(lower, "signature") || strings.HasPrefix(lower, "x-forwarded-") || lower == "forwarded"
	})
	if err != nil {
		return "", err
	}
	if !bytes.Equal(next, s.body) && (!gjson.ParseBytes(next).IsObject() || !reflect.DeepEqual(protectedFields(next, s.info != nil), protectedFields(s.body, s.info != nil))) {
		return "", errors.New("禁止更改路由或计费字段")
	}
	s.body, s.headers = next, h
	return "", nil
}

// 只将解析后的副本交给脚本。内联媒体和认证字段不传入运行时，补丁仍作用在原文上。
func maskBody(v any, index *int) {
	switch obj := v.(type) {
	case map[string]any:
		for k, val := range obj {
			key := strings.ToLower(k)
			switch key {
			case "authorization", "api_key", "apikey", "x-api-key", "access_token", "cookie", "password", "client_secret", "private_key", "refresh_token":
				obj[k] = "[hidden]"
				continue
			}
			if text, ok := val.(string); ok && (strings.HasPrefix(strings.ToLower(strings.TrimSpace(text[:min(len(text), 32)])), "data:") || key == "data" || key == "b64_json" || key == "file_data" || key == "bytesbase64encoded") {
				obj[k] = fmt.Sprintf("[media:%d]", *index)
				(*index)++
				continue
			}
			maskBody(val, index)
		}
	case []any:
		for i, item := range obj {
			if text, ok := item.(string); ok && strings.HasPrefix(strings.ToLower(strings.TrimSpace(text[:min(len(text), 32)])), "data:") {
				obj[i] = fmt.Sprintf("[media:%d]", *index)
				(*index)++
				continue
			}
			maskBody(item, index)
		}
	}
}

// 使用原始数值比较所有同名字段，避免浮点舍入或重复键掩盖更改。
func protectedFields(body []byte, late bool) map[string][]string {
	result := make(map[string][]string)
	var collect func(gjson.Result, string)
	collect = func(obj gjson.Result, prefix string) {
		obj.ForEach(func(k, v gjson.Result) bool {
			key := strings.ToLower(k.String())
			if key != "model" && key != "stream" {
				if !late {
					return true
				}
				switch key {
				case "generationconfig", "generation_config", "parameters", "metadata", "imageconfig", "image_config":
					if v.IsObject() {
						collect(v, prefix+key+".")
						return true
					}
				case "stream_options", "n", "size", "quality", "resolution", "duration", "seconds", "service_tier", "max_tokens", "max_completion_tokens", "max_output_tokens", "maxoutputtokens", "candidatecount", "candidate_count", "batch_size", "num_images", "image_count", "imagesize", "image_size", "include_usage":
				default:
					return true
				}
			}
			raw := v.Raw
			if key == "stream_options" && v.IsObject() {
				var options map[string]any
				if common.UnmarshalJsonStr(raw, &options) == nil {
					if canonical, err := common.Marshal(options); err == nil {
						raw = string(canonical)
					}
				}
			}
			result[prefix+key] = append(result[prefix+key], raw)
			return true
		})
	}
	collect(gjson.ParseBytes(body), "")
	return result
}

// 非文本请求也可在模型映射后拒绝请求，但没有推理参数可写。
func CheckMapped(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	s := callState{info: info, format: info.RelayFormat, model: info.OriginModelName, group: info.UsingGroup, checkOnly: true}
	return s.stage(c, "request")
}

func Reasoning(c *gin.Context, info *relaycommon.RelayInfo) (string, bool, *types.NewAPIError) {
	s := callState{info: info, format: info.RelayFormat, model: info.OriginModelName, group: info.UsingGroup}
	err := s.stage(c, "request")
	return s.effort, s.override, err
}

func Outbound(c *gin.Context, info *relaycommon.RelayInfo, body []byte) ([]byte, *types.NewAPIError) {
	s := callState{info: info, body: body, format: info.GetFinalRequestRelayFormat(), model: info.OriginModelName, group: info.UsingGroup}
	for _, stage := range []string{"ingress", "outbound"} {
		if e := s.stage(c, stage); e != nil {
			return nil, e
		}
	}
	info.PluginHeaders = s.headers
	return s.body, nil
}

func Final(c *gin.Context, info *relaycommon.RelayInfo, body []byte) ([]byte, *types.NewAPIError) {
	s := callState{info: info, body: body, format: info.GetFinalRequestRelayFormat(), model: info.OriginModelName, group: info.UsingGroup, headers: info.PluginHeaders}
	if e := s.stage(c, "egress"); e != nil {
		return nil, e
	}
	raw, _ := c.Get(jsplugin.ContextKeyProvider)
	if p, ok := raw.(*jsplugin.LoadedPlugin); ok && p != nil && p.Meta.PrepareRequest {
		if e := s.run(c, "prepareRequest", binding{plugin: p}); e != nil {
			return nil, e
		}
	}
	info.PluginHeaders = s.headers
	return s.body, nil
}
