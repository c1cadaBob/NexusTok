package relay

import (
	"errors"
	"net/http"

	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relay/requestplugin"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/gin-gonic/gin"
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
	return requestplugin.Final(c, info, body)
}
