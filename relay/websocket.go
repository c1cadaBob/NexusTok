package relay

import (
	"fmt"
	"net/url"

	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func WssHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)

	if info.AliasModel != "" {
		endpoint, err := url.Parse(info.RequestURLPath)
		if err != nil {
			return types.NewError(err, types.ErrorCodeChannelModelMappedError)
		}
		query := endpoint.Query()
		query.Set("model", info.AliasModel)
		endpoint.RawQuery = query.Encode()
		previous := info.RequestURLPath
		info.RequestURLPath = endpoint.String()
		defer func() { info.RequestURLPath = previous }()
		info.UpstreamModelName = info.AliasModel
		info.IsModelMapped = true
	}
	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)
	//var requestBody io.Reader
	//firstWssRequest, _ := c.Get("first_wss_request")
	//requestBody = bytes.NewBuffer(firstWssRequest.([]byte))

	statusCodeMappingStr := c.GetString("status_code_mapping")
	resp, err := adaptor.DoRequest(c, info, nil)
	if err != nil {
		return types.NewError(err, types.ErrorCodeDoRequestFailed)
	}

	if resp != nil {
		info.TargetWs = resp.(*websocket.Conn)
		defer info.TargetWs.Close()
	}

	result, newAPIError := adaptor.DoResponse(c, nil, info)
	usage, _ := result.(*dto.RealtimeUsage)
	if newAPIError != nil {
		if usage != nil && usage.TotalTokens > 0 {
			info.PartialRealtimeUsage = usage
		}
		types.ErrOptionWithSkipRetry()(newAPIError)
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return newAPIError
	}
	if usage == nil {
		return types.NewError(fmt.Errorf("缺少实时语音用量"), types.ErrorCodeBadResponse, types.ErrOptionWithSkipRetry())
	}
	service.PostWssConsumeQuota(c, info, info.UsageModelName(), usage, "")
	return nil
}
