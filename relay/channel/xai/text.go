package xai

import (
	"io"
	"net/http"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/relay/channel/openai"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"

	"github.com/gin-gonic/gin"
)

func streamResponseXAI2OpenAI(xAIResp *dto.ChatCompletionsStreamResponse, usage *dto.Usage) *dto.ChatCompletionsStreamResponse {
	if xAIResp == nil {
		return nil
	}
	if xAIResp.Usage != nil {
		xAIResp.Usage.CompletionTokens = usage.CompletionTokens
	}
	openAIResp := &dto.ChatCompletionsStreamResponse{
		Id:      xAIResp.Id,
		Object:  xAIResp.Object,
		Created: xAIResp.Created,
		Model:   xAIResp.Model,
		Choices: xAIResp.Choices,
		Usage:   xAIResp.Usage,
	}

	return openAIResp
}

func xAIStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	usage := &dto.Usage{}
	var responseTextBuilder strings.Builder
	var toolCount int
	var containStreamUsage bool

	helper.SetEventStreamHeaders(c)

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		var xAIResp *dto.ChatCompletionsStreamResponse
		if err := common.UnmarshalJsonStr(data, &xAIResp); err != nil {
			common.SysLog("error unmarshalling stream response: " + err.Error())
			sr.Error(err)
			return
		}

		if xAIResp == nil {
			return
		}
		openai.ObserveChat(info, data, true)
		// 把 xAI 的usage转换为 OpenAI 的usage
		if xAIResp.Usage != nil {
			containStreamUsage = true
			usage.PromptTokens = xAIResp.Usage.PromptTokens
			usage.TotalTokens = xAIResp.Usage.TotalTokens
			usage.CompletionTokens = max(0, xAIResp.Usage.CompletionTokens, usage.TotalTokens-max(0, usage.PromptTokens))
		}

		openaiResponse := streamResponseXAI2OpenAI(xAIResp, usage)
		_ = openai.ProcessStreamResponse(*openaiResponse, &responseTextBuilder, &toolCount)
		if err := helper.ObjectData(c, openaiResponse); err != nil {
			common.SysLog(err.Error())
			sr.Error(err)
		}
	})

	info.Generation.Unfinished = info.Generation.Unfinished || !info.StreamTerminal
	// 等输入与总量的累计帧都到齐后再推算，避免首帧只有总量时把输入算入输出。
	if u := info.Generation.Usage; u != nil {
		u.CompletionTokens = max(u.CompletionTokens, u.TotalTokens-u.PromptTokens)
		usage.CompletionTokens = u.CompletionTokens
	}
	if !containStreamUsage {
		usage = service.ResponseText2Usage(c, responseTextBuilder.String(), info.UpstreamModelName, info.GetEstimatePromptTokens())
		usage.CompletionTokens += toolCount * 7
	}

	helper.Done(c)
	service.CloseResponseBodyGracefully(resp)
	return usage, nil
}

func xAIHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	var xaiResponse ChatCompletionResponse
	err = common.Unmarshal(responseBody, &xaiResponse)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	openai.ObserveChat(info, string(responseBody), false)
	if xaiResponse.Usage != nil {
		xaiResponse.Usage.CompletionTokens = max(0, xaiResponse.Usage.CompletionTokens, xaiResponse.Usage.TotalTokens-max(0, xaiResponse.Usage.PromptTokens))
		if u := info.Generation.Usage; u != nil {
			u.CompletionTokens = xaiResponse.Usage.CompletionTokens
		}
		xaiResponse.Usage.CompletionTokenDetails.TextTokens = max(0, xaiResponse.Usage.CompletionTokens-max(0, xaiResponse.Usage.CompletionTokenDetails.ReasoningTokens))
	}

	// new body
	encodeJson, err := common.Marshal(xaiResponse)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}

	service.IOCopyBytesGracefully(c, resp, encodeJson)

	if xaiResponse.Usage != nil {
		return xaiResponse.Usage, nil
	}
	if info.Generation.Unfinished && !info.Generation.HasOutput {
		return &dto.Usage{}, nil
	}
	var output strings.Builder
	for _, choice := range xaiResponse.Choices {
		output.WriteString(choice.Message.StringContent())
		output.WriteString(choice.Message.GetReasoningContent())
		for _, tool := range choice.Message.ParseToolCalls() {
			output.WriteString(tool.Function.Name)
			output.WriteString(tool.Function.Arguments)
		}
	}
	return service.ResponseText2Usage(c, output.String(), info.UpstreamModelName, info.GetEstimatePromptTokens()), nil
}
