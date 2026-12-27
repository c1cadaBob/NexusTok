package relay

import (
	"errors"
	"io"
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
