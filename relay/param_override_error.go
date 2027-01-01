package relay

import (
	"errors"
	"net/http"

	"github.com/c1cadaBob/NexusTok/constant"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relay/requestplugin"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func newAPIErrorFromParamOverride(err error) *types.NewAPIError {
	if fixedErr, ok := relaycommon.AsParamOverrideReturnError(err); ok {
		return relaycommon.NewAPIErrorFromParamOverride(fixedErr)
	}
	if errors.Is(err, relaycommon.ErrParamOverrideRequestType) {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	return types.NewError(err, types.ErrorCodeChannelParamOverrideInvalid, types.ErrOptionWithSkipRetry())
}

// 渠道覆盖在请求插件之后执行。最终只读检查完成后才允许提供商准备请求。
func applyOutboundOverrides(c *gin.Context, info *relaycommon.RelayInfo, body []byte) ([]byte, *types.NewAPIError) {
	body, apiErr := requestplugin.Outbound(c, info, body)
	if apiErr != nil {
		return nil, apiErr
	}
	if len(info.ParamOverride) == 0 {
		return body, nil
	}
	body, err := relaycommon.ApplyParamOverrideWithRelayInfo(body, info)
	if err != nil {
		return nil, newAPIErrorFromParamOverride(err)
	}
	return body, nil
}

func prepareJSONRequest(c *gin.Context, info *relaycommon.RelayInfo, body []byte) ([]byte, *types.NewAPIError) {
	body, apiErr := applyOutboundOverrides(c, info, body)
	if apiErr != nil {
		return nil, apiErr
	}
	return finalizeJSONRequest(c, info, body)
}

func finalizeJSONRequest(c *gin.Context, info *relaycommon.RelayInfo, body []byte) ([]byte, *types.NewAPIError) {
	body, apiErr := requestplugin.Final(c, info, body)
	if apiErr != nil {
		return nil, apiErr
	}
	if apiErr := ValidateAliasRequest(info, body); apiErr != nil {
		return nil, apiErr
	}
	return body, nil
}

// ValidateAliasRequest 在参数覆盖和插件处理之后核验出站名。路径型协议可以省略 JSON 模型字段。
func ValidateAliasRequest(info *relaycommon.RelayInfo, body []byte) *types.NewAPIError {
	if !info.HasChannelMeta() || info.AliasModel == "" {
		return nil
	}
	value := gjson.GetBytes(body, "model")
	valid := value.Type == gjson.String && value.Str == info.AliasModel
	gemini := info.ApiType == constant.APITypeGemini || info.RelayFormat == types.RelayFormatGemini &&
		(info.ApiType == constant.APITypeNewAPI || info.ApiType == constant.APITypeSub2API)
	if gemini {
		valid = valid || !value.Exists() || value.Str == "models/"+info.AliasModel
		if info.IsGeminiBatchEmbedding {
			requests := gjson.GetBytes(body, "requests")
			valid = valid && requests.IsArray() && len(requests.Array()) > 0
			requests.ForEach(func(_, item gjson.Result) bool {
				valid = valid && item.Get("model").Str == "models/"+info.AliasModel
				return valid
			})
		} else if info.IsNativeGeminiEmbedding() {
			valid = value.Str == "models/"+info.AliasModel
		}
	}
	if !valid || info.UpstreamModelName != info.AliasModel {
		return newAPIErrorFromParamOverride(errors.New("最终请求模型与选中密钥的模型不一致"))
	}
	return nil
}
