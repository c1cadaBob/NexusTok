package relay

import (
	"bytes"
	stdbase64 "encoding/base64"
	"errors"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/setting/model_setting"
	"github.com/tidwall/gjson"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/relay/channel/gemini"
	"github.com/c1cadaBob/NexusTok/relay/channel/jimeng"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	relaymode "github.com/c1cadaBob/NexusTok/relay/constant"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	kitreasoning "github.com/c1cadaBob/NexusTok/relaykit/relayconvert/reasoning"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/c1cadaBob/NexusTok/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOptInSafeToolLossRejectedAsBadRequestWithAdminDiagnostics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	info := &relaycommon.RelayInfo{
		OriginModelName: "gpt-4o",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-4o",
			ChannelOtherSettings: dto.ChannelOtherSettings{
				ToolLossPolicy: string(types.ConversionLossPolicySafe),
			},
		},
	}

	tools, err := common.Marshal([]map[string]any{{"codeExecution": map[string]any{}}})
	require.NoError(t, err)
	req := &dto.GeminiChatRequest{
		Contents: []dto.GeminiChatContent{
			{Role: "user", Parts: []dto.GeminiPart{{Text: "run this"}}},
		},
		Tools: tools,
	}

	result, convErr := service.ConvertRequest(c, info, types.RelayFormatOpenAI, req)
	require.Error(t, convErr)
	var loss *types.ConversionLossError
	require.ErrorAs(t, convErr, &loss)
	require.NotEmpty(t, loss.Diagnostics)
	require.NotNil(t, result)

	apiErr := newConvertRequestFailedError(c, info, convErr)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	assert.Equal(t, types.ErrorCodeConvertRequestFailed, apiErr.GetErrorCode())
	assert.True(t, types.IsSkipRetryError(apiErr))

	diagnostics := info.ConversionDiagnostics()
	require.NotEmpty(t, diagnostics)
	assert.True(t, hasHostDiagnosticCode(diagnostics, "unsupported_hosted_tool"))

	other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1)
	adminInfo, ok := other.Snapshot()["admin_info"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, adminInfo, "conversion_diagnostics")
}

func TestUnknownModelModifierIsBadRequestWithoutRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	info := &relaycommon.RelayInfo{
		OriginModelName: "m@thinkin:on",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "m@thinkin:on",
		},
	}
	err := helper.ApplyReasoningModelSuffix(c, info)
	require.Error(t, err)
	require.True(t, kitreasoning.IsClientError(err))
	assert.Contains(t, err.Error(), `unsupported model modifier "thinkin"`)
	assert.Contains(t, err.Error(), "re:")

	apiErr := newConvertRequestFailedError(c, info, err)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	assert.Equal(t, types.ErrorCodeConvertRequestFailed, apiErr.GetErrorCode())
	assert.True(t, types.IsSkipRetryError(apiErr))
}

func hasHostDiagnosticCode(diagnostics []types.ConversionDiagnostic, code string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == code {
			return true
		}
	}
	return false
}

func TestParamOverrideFailureClassification(t *testing.T) {
	condition := func(mode string, value any) map[string]any {
		return map[string]any{"operations": []any{map[string]any{
			"path": "max_tokens", "mode": "set", "value": 512,
			"conditions": []any{map[string]any{"path": "temperature", "mode": mode, "value": value}},
		}}}
	}
	for _, tc := range []struct {
		name     string
		body     string
		override map[string]any
		code     types.ErrorCode
		status   int
		local    bool
	}{
		{name: "numeric rule meets a string request value", body: `{"temperature":"hot"}`, override: condition("gt", 1), code: types.ErrorCodeInvalidRequest, status: http.StatusBadRequest, local: true},
		{name: "equality rule meets a request value of another type", body: `{"temperature":"1"}`, override: condition("full", 1), code: types.ErrorCodeInvalidRequest, status: http.StatusBadRequest, local: true},
		{name: "numeric rule with a non-numeric rule value", body: `{"temperature":2}`, override: condition("gt", "1"), code: types.ErrorCodeChannelParamOverrideInvalid, status: http.StatusInternalServerError, local: false},
		{name: "unsupported comparison mode", body: `{"temperature":2}`, override: condition("between", 1), code: types.ErrorCodeChannelParamOverrideInvalid, status: http.StatusInternalServerError, local: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := relaycommon.ApplyParamOverride([]byte(tc.body), tc.override, nil)
			require.Error(t, err)

			apiErr := newAPIErrorFromParamOverride(err)

			assert.Equal(t, tc.code, apiErr.GetErrorCode())
			assert.Equal(t, tc.status, apiErr.StatusCode)
			assert.Equal(t, tc.local, service.IsLocalRelayError(apiErr))
			assert.True(t, types.IsSkipRetryError(apiErr))
		})
	}
}

func TestLocalRequestErrorsDoNotDisableChannel(t *testing.T) {
	prev, keywords, ranges := common.AutomaticDisableChannelEnabled, operation_setting.AutomaticDisableKeywords, operation_setting.AutomaticDisableStatusCodeRanges
	t.Cleanup(func() {
		common.AutomaticDisableChannelEnabled, operation_setting.AutomaticDisableKeywords, operation_setting.AutomaticDisableStatusCodeRanges = prev, keywords, ranges
	})
	common.AutomaticDisableChannelEnabled = true
	operation_setting.AutomaticDisableKeywords = []string{"permission denied"}
	require.NoError(t, operation_setting.AutomaticDisableStatusCodesFromString("401"))
	keyword := errors.New("permission denied")
	upstream := types.NewOpenAIError(keyword, types.ErrorCodeBadResponseStatusCode, 401)
	for _, tc := range []struct {
		err            *types.NewAPIError
		local, disable bool
	}{
		{types.NewError(keyword, types.ErrorCodeConvertRequestFailed), true, false},
		{types.NewErrorWithStatusCode(errors.New("本地拒绝"), types.ErrorCodeInvalidRequest, 401), true, false},
		{types.NewError(keyword, types.ErrorCodeBadResponseBody), false, true},
		{types.NewError(errors.New("配置错误"), types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry()), false, true},
		{types.NewErrorWithStatusCode(upstream, types.ErrorCodeInvalidRequest, 401), false, true},
		{types.NewError(errors.New("连接失败"), types.ErrorCodeDoRequestFailed), false, false},
	} {
		assert.Equal(t, tc.local, service.IsLocalRelayError(tc.err), tc.err.GetErrorCode())
		assert.Equal(t, tc.disable, service.ShouldDisableChannel(tc.err), tc.err.GetErrorCode())
	}
}

func TestDeliveredImagePriceRatio(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		imagen     bool
		want       int
	}{
		{"Imagen 过滤与空图", `{"predictions":[{"raiFilteredReason":"filtered","bytesBase64Encoded":"aA=="},{"bytesBase64Encoded":"aQ=="},{"bytesBase64Encoded":""}]}`, true, 1},
		{"即梦多种表示", `{"code":10000,"data":{"image_urls":["url1","url2",""],"binary_data_base64":["YQ==",""]}}`, false, 2},
		{"Imagen 全部过滤", `{"predictions":[{"raiFilteredReason":"filtered"}]}`, true, 0},
		{"即梦空响应", `{"code":10000,"data":{"image_urls":[" "]}}`, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
			info := &relaycommon.RelayInfo{RelayMode: relaymode.RelayModeImagesGenerations, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "imagen"}}
			info.PriceData.UsePrice = true
			info.PriceData.AddOtherRatio("n", 3)
			resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}
			var apiErr *types.NewAPIError
			if tc.imagen {
				_, apiErr = new(gemini.Adaptor).DoResponse(ctx, resp, info)
			} else {
				_, apiErr = new(jimeng.Adaptor).DoResponse(ctx, resp, info)
			}
			if tc.want == 0 {
				require.NotNil(t, apiErr)
				assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
				assert.True(t, types.IsSkipRetryError(apiErr))
				assert.False(t, ctx.Writer.Written())
				return
			}
			require.Nil(t, apiErr)
			assert.Equal(t, float64(tc.want), info.PriceData.OtherRatios()["n"])
		})
	}
}

func captureGeminiRequest(t *testing.T, endpoint, input string, channelPass bool) ([]byte, *types.NewAPIError) {
	t.Helper()
	received := make(chan []byte, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if assert.NoError(t, err) {
			received <- data
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"error":{"message":"fixture upstream failure"}}`)
	}))
	t.Cleanup(upstream.Close)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/"+endpoint, strings.NewReader(input))
	c.Request.Header.Set("Content-Type", "application/json")
	model, _, _ := strings.Cut(endpoint, ":")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeGemini)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, model)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: channelPass})
	req, err := helper.GetAndValidateRequest(c, types.RelayFormatGemini)
	require.NoError(t, err)
	req.SetModelName(model)
	info := &relaycommon.RelayInfo{
		Request: req, OriginModelName: model, RelayFormat: types.RelayFormatGemini,
		RelayMode: relaymode.RelayModeGemini, RequestURLPath: c.Request.URL.Path,
	}
	before, err := common.Marshal(req)
	require.NoError(t, err)
	var apiErr *types.NewAPIError
	if _, ok := req.(*dto.GeminiChatRequest); ok {
		apiErr = GeminiHelper(c, info)
	} else {
		apiErr = GeminiEmbeddingHandler(c, info)
	}
	require.NotNil(t, apiErr)
	after, err := common.Marshal(req)
	require.NoError(t, err)
	assert.JSONEq(t, string(before), string(after), "retries must see the original input")
	select {
	case data := <-received:
		require.Equal(t, http.StatusBadGateway, apiErr.StatusCode, apiErr.Error())
		return data, apiErr
	default:
		return nil, apiErr
	}
}

func TestGeminiInlineDataForwarding(t *testing.T) {
	service.InitHttpClient()
	settings := model_setting.GetGlobalSettings()
	previous := settings.PassThroughRequestEnabled
	settings.PassThroughRequestEnabled = false
	t.Cleanup(func() { settings.PassThroughRequestEnabled = previous })

	const generate = "gemini-2.5-flash:generateContent"
	const webp = "UklGRj4AAABXRUJQVlA4TDEAAAAvRUARAP8nEEjx+8M3ARMw/xmfPgEQKW5/9SP6nz4QCZDY/H/TLSYKETEB6cf5P7gBAA=="
	imageBytes, err := stdbase64.StdEncoding.DecodeString(webp)
	require.NoError(t, err)
	urlSafe := stdbase64.RawURLEncoding.EncodeToString(imageBytes)
	body := `{"contents":[
		{"role":"user","parts":[{"text":"-_8"},{"inlineData":{"mimeType":"image/webp","data":"` + urlSafe + `"}}]},
		{"role":"model","parts":[{"inline_data":{"mime_type":"audio/wav","data":"-_8="},"thoughtSignature":"-_8"}]},
		{"role":"user","parts":[
			{"inlineData":{"mimeType":"application/pdf","data":"+/8"}},
			{"inlineData":{"mimeType":"image/webp","data":"` + webp + `"}},
			{"fileData":{"fileUri":"gs://bucket/-_8"}},
			{"functionResponse":{"name":"capture","response":{"data":"-_8"},"parts":[
				{"inlineData":{"mimeType":"image/webp","displayName":"capture","data":"` + urlSafe + `"}}
			]}}
		]}
	]}`
	t.Run("normalize each inline part", func(t *testing.T) {
		got, _ := captureGeminiRequest(t, generate, body, false)
		contents := gjson.GetBytes(got, "contents")
		assert.Equal(t, "-_8", contents.Get("0.parts.0.text").Str)
		assert.Equal(t, webp, contents.Get("0.parts.1.inlineData.data").Str)
		assert.Equal(t, "+/8=", contents.Get("1.parts.0.inlineData.data").Str)
		assert.Equal(t, "-_8", contents.Get("1.parts.0.thoughtSignature").Str)
		assert.Equal(t, "+/8=", contents.Get("2.parts.0.inlineData.data").Str)
		assert.Equal(t, webp, contents.Get("2.parts.1.inlineData.data").Str)
		assert.Equal(t, "gs://bucket/-_8", contents.Get("2.parts.2.fileData.fileUri").Str)
		response := contents.Get("2.parts.3.functionResponse")
		assert.Equal(t, "-_8", response.Get("response.data").Str)
		assert.Equal(t, webp, response.Get("parts.0.inlineData.data").Str)
		assert.Equal(t, "capture", response.Get("parts.0.inlineData.displayName").Str)
	})

	malformed := strings.Replace(body, "+/8", "a!b=", 1)
	t.Run("malformed media stays local", func(t *testing.T) {
		got, apiErr := captureGeminiRequest(t, generate, malformed, false)
		assert.Nil(t, got)
		assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
		assert.Equal(t, types.ErrorCodeConvertRequestFailed, apiErr.GetErrorCode())
		assert.True(t, types.IsSkipRetryError(apiErr))
	})

	t.Run("channel pass-through", func(t *testing.T) {
		got, _ := captureGeminiRequest(t, generate, body, true)
		assert.Equal(t, body, string(got))
	})

	t.Run("global pass-through", func(t *testing.T) {
		settings.PassThroughRequestEnabled = true
		t.Cleanup(func() { settings.PassThroughRequestEnabled = false })
		got, _ := captureGeminiRequest(t, generate, malformed, false)
		assert.Equal(t, malformed, string(got))
	})

	t.Run("batched contents and system instruction", func(t *testing.T) {
		input := `{"requests":[{
			"systemInstruction":{"parts":[{"text":"read this"},{"inlineData":{"mimeType":"text/plain","data":"YQ"}}]},
			"contents":[{"parts":[{"inlineData":{"mimeType":"text/plain","data":" YWJj\r\nZA== "}}]}]
		}]}`
		got, _ := captureGeminiRequest(t, generate, input, false)
		request := gjson.GetBytes(got, "requests.0")
		assert.Equal(t, "YQ==", request.Get("systemInstruction.parts.1.inlineData.data").Str)
		assert.Equal(t, "YWJjZA==", request.Get("contents.0.parts.0.inlineData.data").Str)
	})

	t.Run("embeddings", func(t *testing.T) {
		input := `{"content":{"parts":[{"inlineData":{"mimeType":"image/webp","data":"data:image/webp;base64,` + urlSafe + `"}}]}}`
		got, _ := captureGeminiRequest(t, "gemini-embedding-2:embedContent", input, false)
		assert.Equal(t, webp, gjson.GetBytes(got, "content.parts.0.inlineData.data").Str)
		got, _ = captureGeminiRequest(t, "gemini-embedding-2:batchEmbedContents", `{"requests":[`+input+`]}`, false)
		assert.Equal(t, webp, gjson.GetBytes(got, "requests.0.content.parts.0.inlineData.data").Str)
		got, _ = captureGeminiRequest(t, "gemini-embedding-2:embedContent", input, true)
		assert.Equal(t, "data:image/webp;base64,"+urlSafe, gjson.GetBytes(got, "content.parts.0.inlineData.data").Str)
	})
}

func TestBase64MediaVariantsAndClientErrorClassification(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 5, 4))
	for y := range 4 {
		for x := range 5 {
			img.SetNRGBA(x, y, color.NRGBA{
				R: byte(255 - x*17),
				G: byte(250 - y*23),
				B: byte(248 - (x+y)*19),
				A: 255,
			})
		}
	}
	var pngBuf bytes.Buffer
	require.NoError(t, png.Encode(&pngBuf, img))
	pngBytes := pngBuf.Bytes()
	stdB64 := stdbase64.StdEncoding.EncodeToString(pngBytes)
	urlB64 := stdbase64.URLEncoding.EncodeToString(pngBytes)
	require.Contains(t, urlB64, "-", "fixture must exercise URL-safe alphabet")
	require.Contains(t, urlB64, "_", "fixture must exercise URL-safe alphabet")
	require.True(t, strings.HasSuffix(stdB64, "="), "fixture must exercise padding removal")

	t.Run("accepts RFC 4648 base64 variants and normalizes cached payload", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			data string
		}{
			{name: "standard padded", data: stdB64},
			{name: "standard unpadded", data: stdbase64.RawStdEncoding.EncodeToString(pngBytes)},
			{name: "url-safe padded", data: urlB64},
			{name: "url-safe unpadded", data: stdbase64.RawURLEncoding.EncodeToString(pngBytes)},
			{name: "data url with surrounding whitespace", data: "  data:image/png;base64, " + urlB64 + "\n"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				source := types.NewBase64FileSource(tc.data, "image/png")

				cfg, format, err := service.GetImageConfig(c, source)
				require.NoError(t, err)
				assert.Equal(t, 5, cfg.Width)
				assert.Equal(t, 4, cfg.Height)
				assert.Equal(t, "png", format)

				normalized, mimeType, err := service.GetBase64Data(c, source)
				require.NoError(t, err)
				assert.Equal(t, "image/png", mimeType)
				assert.Equal(t, stdB64, normalized)

				imgCfg, imgFmt, clean, err := service.DecodeBase64ImageData(tc.data)
				require.NoError(t, err)
				assert.Equal(t, 5, imgCfg.Width)
				assert.Equal(t, 4, imgCfg.Height)
				assert.Equal(t, "png", imgFmt)
				assert.Equal(t, stdB64, clean)
			})
		}
	})

}

func TestInvalidInlineMediaIsNotChannelFailure(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	data := strings.Repeat("YWJj", 40)
	_, err := service.LoadFileSource(c, types.NewBase64FileSource(data+"YQ==", "text/plain"))
	require.NoError(t, err)
	for _, bad := range []string{data + "YQ!=", "data:image/png;base64,", "+_8=", "a", "YQ==="} {
		_, err := service.LoadFileSource(c, types.NewBase64FileSource(bad, "text/plain"))
		require.Error(t, err)
		apiErr := newConvertRequestFailedError(c, &relaycommon.RelayInfo{}, err)
		assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
		assert.True(t, types.IsSkipRetryError(apiErr))
		assert.True(t, service.IsMediaInputError(apiErr))
	}
	assert.False(t, service.IsMediaInputError(newConvertRequestFailedError(c, &relaycommon.RelayInfo{}, io.ErrUnexpectedEOF)))
}

func TestOutboundImageCountBeforeSending(t *testing.T) {
	service.InitHttpClient()
	previous := common.GetDiskCacheConfig()
	settings := model_setting.GetGlobalSettings()
	original := settings.PassThroughRequestEnabled
	settings.PassThroughRequestEnabled = false
	t.Cleanup(func() { common.SetDiskCacheConfig(previous); settings.PassThroughRequestEnabled = original })
	const valid = `{"model":"gpt-image-1","prompt":"图片","n":2}`
	for _, tc := range []struct {
		name                   string
		body                   string
		disk, passthrough, ali bool
		override               map[string]any
		send                   bool
	}{
		{name: "完整回放磁盘请求", body: valid, disk: true, passthrough: true, send: true},
		{name: "透传重复数量", body: `{"model":"gpt-image-1","n":129,"n":2}`, passthrough: true},
		{name: "磁盘转义重复数量", body: `{"model":"gpt-image-1","n":3,"\u006e":2}`, disk: true, passthrough: true},
		{name: "保留入口零值", body: `{"model":"gpt-image-1","n":0}`, passthrough: true, send: true},
		{name: "允许等量覆盖", body: valid, override: map[string]any{"n": 2}, send: true},
		{name: "覆盖数量不匹配", body: valid, override: map[string]any{"n": 3}},
		{name: "覆盖超出上限", body: valid, override: map[string]any{"n": dto.MaxImageN + 1}},
		{name: "覆盖超大无符号整数", body: valid, override: map[string]any{"n": uint64(18446744073686646784)}},
		{name: "覆盖非法类型", body: valid, override: map[string]any{"n": "2"}},
		{name: "阿里嵌套数量冲突", body: `{"model":"gpt-image-1","n":2,"parameters":{"n":3}}`, disk: true, passthrough: true, ali: true},
		{name: "阿里转换后参数越界", body: valid, ali: true, override: map[string]any{"parameters": map[string]any{"n": dto.MaxImageN + 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			common.SetDiskCacheConfig(common.DiskCacheConfig{Enabled: tc.disk, ThresholdMB: 0, MaxSizeMB: 16, Path: t.TempDir()})
			received := make(chan []byte, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				received <- data
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, `{"error":{"message":"fixture upstream failure"}}`)
			}))
			t.Cleanup(upstream.Close)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			channelType := constant.ChannelTypeOpenAI
			if tc.ali {
				channelType = constant.ChannelTypeAli
			}
			common.SetContextKey(c, constant.ContextKeyChannelType, channelType)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-image-1")
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: tc.passthrough})
			common.SetContextKey(c, constant.ContextKeyChannelParamOverride, tc.override)
			request, err := helper.GetAndValidOpenAIImageRequest(c, relaymode.RelayModeImagesGenerations)
			require.NoError(t, err)
			info := &relaycommon.RelayInfo{Request: request, OriginModelName: request.Model, RelayFormat: types.RelayFormatOpenAIImage, RelayMode: relaymode.RelayModeImagesGenerations, RequestURLPath: c.Request.URL.Path}
			apiErr := ImageHelper(c, info)
			require.NotNil(t, apiErr)
			if !tc.send {
				assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode, apiErr.Error())
				assert.Equal(t, types.ErrorCodeInvalidRequest, apiErr.GetErrorCode())
				assert.True(t, types.IsSkipRetryError(apiErr))
				assert.Empty(t, received)
				return
			}
			require.Equal(t, http.StatusBadGateway, apiErr.StatusCode, apiErr.Error())
			require.Len(t, received, 1)
			data := <-received
			if tc.passthrough {
				assert.Equal(t, tc.body, string(data))
			} else {
				assert.Equal(t, int64(2), gjson.GetBytes(data, "n").Int())
			}
		})
	}
}

func TestAliasRequestAndStructuredResponse(t *testing.T) {
	info := &relaycommon.RelayInfo{OriginModelName: "standard", RelayFormat: types.RelayFormatOpenAI, ChannelMeta: &relaycommon.ChannelMeta{ApiType: constant.APITypeNewAPI, AliasModel: "private", UpstreamModelName: "private", ChannelBaseUrl: "https://example.invalid"}}
	for _, body := range []string{`{}`, `{"model":"standard"}`, `{"model":null}`, `{"model":"models/private"}`} {
		require.NotNil(t, ValidateAliasRequest(info, []byte(body)))
	}
	require.Nil(t, ValidateAliasRequest(info, []byte(`{"model":"private","temperature":0,"stream":false}`)))
	for _, typ := range []int{constant.APITypeNewAPI, constant.APITypeSub2API, constant.APITypeOpenAI} {
		info.RequestURLPath = "/v1/engines/standard/embeddings?api-version=1&x=%2B"
		path, err := GetAdaptor(typ).GetRequestURL(info)
		require.NoError(t, err)
		assert.Equal(t, "https://example.invalid/v1/engines/private/embeddings?api-version=1&x=%2B", path)
		info.RequestURLPath = "/v1/chat/completions?after=/models/standard:test"
		path, err = GetAdaptor(typ).GetRequestURL(info)
		require.NoError(t, err)
		assert.Equal(t, "https://example.invalid"+info.RequestURLPath, path)
	}
	info.RelayFormat = types.RelayFormatGemini
	info.IsGeminiBatchEmbedding = true
	require.Nil(t, ValidateAliasRequest(info, []byte(`{"requests":[{"model":"models/private"}]}`)))
	for _, body := range []string{`{"requests":[]}`, `{"requests":[{"model":"models/private"},{"model":"models/standard"}]}`, `{}`} {
		require.NotNil(t, ValidateAliasRequest(info, []byte(body)))
	}
	info.IsGeminiBatchEmbedding = false
	for _, action := range []string{"generateContent", "streamGenerateContent", "embedContent", "batchEmbedContents"} {
		info.RequestURLPath = "/v1beta/models/standard:" + action + "?alt=sse"
		path, err := GetAdaptor(info.ApiType).GetRequestURL(info)
		require.NoError(t, err)
		assert.Equal(t, "https://example.invalid/v1beta/models/private:"+action+"?alt=sse", path)
		assert.Contains(t, info.RequestURLPath, "/models/standard:")
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	common.SetContextKey(c, constant.ContextKeyModelAlias, "private")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "standard")
	require.NoError(t, helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: "response.created"}, `{"response":{"model":"private","output_text":"private","usage":{"total_tokens":7}}}`))
	require.NoError(t, helper.ClaudeChunkData(c, dto.ClaudeResponse{Type: "message_start"}, `{"message":{"model":"private","content":[{"type":"tool_use","input":{"model":"private"}}]}}`))
	helper.Done(c)
	assert.Equal(t, "event: response.created\ndata: "+`{"response":{"model":"standard","output_text":"private","usage":{"total_tokens":7}}}`+"\n\nevent: message_start\ndata: "+`{"message":{"model":"standard","content":[{"type":"tool_use","input":{"model":"private"}}]}}`+"\n\ndata: [DONE]\n\n", rec.Body.String())
	assert.Equal(t, `{"session":{"model":"private"},"input":{"model":"standard"}}`, string(service.RewriteProtocolModel([]byte(`{"session":{"model":"standard"},"input":{"model":"standard"}}`), "private")))
	assert.Equal(t, `{"modelVersion":"standard","signature":"private"}`, string(service.RewriteProtocolModel([]byte(`{"modelVersion":"private","signature":"private"}`), "standard")))
}

func TestAliasMultipartModel(t *testing.T) {
	for _, field := range []string{"image", "file"} {
		t.Run(field, func(t *testing.T) {
			var original bytes.Buffer
			writer := multipart.NewWriter(&original)
			require.NoError(t, writer.WriteField("model", "standard"))
			require.NoError(t, writer.WriteField("prompt", "standard/private"))
			file, err := writer.CreateFormFile(field, "sample.png")
			require.NoError(t, err)
			_, err = file.Write([]byte("fixture"))
			require.NoError(t, err)
			require.NoError(t, writer.Close())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			defer common.CleanupBodyStorage(c)
			c.Request = httptest.NewRequest(http.MethodPost, "/", &original)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			info := &relaycommon.RelayInfo{OriginModelName: "standard", ChannelMeta: &relaycommon.ChannelMeta{AliasModel: "private"}}
			adaptor := GetAdaptor(constant.APITypeOpenAI)
			var body io.Reader
			if field == "image" {
				info.RelayMode = relaymode.RelayModeImagesEdits
				req := dto.ImageRequest{Model: "standard"}
				require.NoError(t, helper.ModelMappedHelper(c, info, &req))
				result, err := adaptor.ConvertImageRequest(c, info, req)
				require.NoError(t, err)
				body = result.(io.Reader)
			} else {
				info.RelayMode = relaymode.RelayModeAudioTranscription
				req := dto.AudioRequest{Model: "standard"}
				require.NoError(t, helper.ModelMappedHelper(c, info, &req))
				body, err = adaptor.ConvertAudioRequest(c, info, req)
				require.NoError(t, err)
			}
			_, params, err := mime.ParseMediaType(c.Request.Header.Get("Content-Type"))
			require.NoError(t, err)
			form, err := multipart.NewReader(body, params["boundary"]).ReadForm(4096)
			require.NoError(t, err)
			defer form.RemoveAll()
			assert.Equal(t, []string{"private"}, form.Value["model"])
			assert.Equal(t, []string{"standard/private"}, form.Value["prompt"])
			require.Len(t, form.File[field], 1)
			assert.EqualValues(t, 7, form.File[field][0].Size)
		})
	}
}
