package openai

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/logger"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"

	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/tidwall/gjson"
)

func responsesItemHasOutput(item *dto.ResponsesOutput) bool {
	switch item.Type {
	case "message", "reasoning":
		for _, part := range item.Content {
			if part.Text != "" || part.Type == "refusal" || len(part.Annotations) > 0 {
				return true
			}
		}
		for _, part := range item.Summary {
			if part.Text != "" {
				return true
			}
		}
		return false
	case dto.ResponsesOutputTypeImageGenerationCall:
		return item.Result != ""
	case dto.BuildInCallWebSearchCall, dto.BuildInCallFileSearchCall:
		// 仅声明搜索正在准备，尚未执行且没有实际输出。
		return item.Status == "completed" || gjson.GetBytes(item.Action, "type").Str != "" ||
			gjson.GetBytes(item.Queries, "0").Exists() || gjson.GetBytes(item.Results, "0").Exists()
	default:
		return item.Type != ""
	}
}

// 只检查加密推理是否存在，不保存原文。消息占位、未执行搜索和用量快照不算已交付。
func observeResponses(info *relaycommon.RelayInfo, tools *responsesToolUsage, event *dto.ResponsesStreamResponse, raw []byte) bool {
	g := &info.Generation
	hasOutput := event.Delta != "" || lo.FromPtr(event.Text) != "" || lo.FromPtr(event.Arguments) != "" ||
		lo.FromPtr(event.Input) != "" || event.Type == "response.image_generation_call.partial_image" ||
		event.Type == "response.refusal.done" || event.Part != nil && event.Part.Text != ""
	if item := event.Item; item != nil {
		hasOutput = hasOutput || responsesItemHasOutput(item) || item.Type == "reasoning" && gjson.GetBytes(raw, "item.encrypted_content").Str != ""
		if event.Type == dto.ResponsesOutputTypeItemAdded || event.Type == dto.ResponsesOutputTypeItemDone {
			tools.observe(info, item, event.OutputIndex, event)
		}
	}
	r := event.Response
	jsonBody := event.Type == ""
	if r != nil {
		prefix := "response."
		if jsonBody {
			prefix = ""
		}
		status := strings.ToLower(r.StatusString())
		if status == "incomplete" || status == "failed" || jsonBody && status == "" {
			g.Unfinished = true
		}
		if r.IncompleteDetails != nil {
			switch r.IncompleteDetails.Reason {
			case "content_filter", "safety", "content_policy_violation":
				g.Rejected = true
			}
		}
		if r.Usage != nil {
			u := relayconvert.NormalizeResponsesUsage(r.Usage)
			dto.MergeUsageNonZero(u, &dto.Usage{CompletionTokenDetails: r.Usage.CompletionTokenDetails, PromptCacheHitTokens: r.Usage.PromptCacheHitTokens})
			observeOpenAIUsage(info, u, gjson.GetBytes(raw, prefix+"usage"))
		}
		for i := range r.Output {
			item := &r.Output[i]
			hasOutput = hasOutput || responsesItemHasOutput(item) || item.Type == "reasoning" && gjson.GetBytes(raw, prefix+"output."+strconv.Itoa(i)+".encrypted_content").Str != ""
			if jsonBody || event.IsTerminal() {
				tools.observe(info, item, &i, nil)
			}
		}
	}
	if jsonBody && r != nil {
		service.EstimateForwardedOutput(info, func() string { return service.ExtractOutputTextFromResponses(r) })
	}
	if event.Type == "response.incomplete" || event.IsFailure() {
		g.Unfinished = true
	}
	if event.FailureType() == dto.ResponsesEventCancelled {
		g.Rejected = true
	}
	if jsonBody || event.IsTerminal() || event.IsFailure() {
		tools.snapshot(info, raw)
	}
	g.HasOutput = g.HasOutput || hasOutput
	return hasOutput
}

func OaiResponsesHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	// read response body
	var responsesResponse dto.OpenAIResponsesResponse
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	err = common.Unmarshal(responseBody, &responsesResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	var tools responsesToolUsage
	observeResponses(info, &tools, &dto.ResponsesStreamResponse{Response: &responsesResponse}, responseBody)
	tools.commit(info)
	if kind := responsesResponse.FailureType(); kind != "" {
		return nil, types.NewErrorWithStatusCode(fmt.Errorf("上游 Responses 请求未完成 (%s)", kind), types.ErrorCodeBadResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	if oaiError := responsesResponse.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}

	// 写入新的 response body
	service.IOCopyBytesGracefully(c, resp, responseBody)

	// compute usage
	usage := relayconvert.NormalizeResponsesUsage(responsesResponse.Usage)
	imageCounter := &relaycommon.ImageGenerationCallCounter{}
	if !relaycommon.IsNonBillableResponsesStatus(responsesResponse.Status) {
		for i := range responsesResponse.Output {
			idx := i
			imageCounter.Observe(&responsesResponse.Output[i], &idx)
		}
	}
	imageCounter.Commit(info)

	return usage, nil
}

func OaiResponsesStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, "invalid response or response body")
		return nil, types.NewError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse)
	}

	defer service.CloseResponseBodyGracefully(resp)

	var usage = &dto.Usage{}
	var responseTextBuilder strings.Builder
	var tools responsesToolUsage
	imageCounter := &relaycommon.ImageGenerationCallCounter{}
	imageCommitted := false
	failed := false

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {

		// 检查当前数据是否包含 completed 状态和 usage 信息
		var streamResponse dto.ResponsesStreamResponse
		if err := decodeResponsesFrame(data, &streamResponse); err != nil {
			logger.LogError(c, "failed to unmarshal stream response: "+err.Error())
			failed = true
			sr.Stop(err)
			return
		}
		hasOutput := observeResponses(info, &tools, &streamResponse, common.StringToByteSlice(data))
		if streamResponse.Response != nil && streamResponse.Response.Usage != nil {
			usage = dto.MergeUsageNonZero(usage, relayconvert.NormalizeResponsesUsage(streamResponse.Response.Usage))
		}
		if streamResponse.IsFailure() {
			failed = true
			imageCounter.Reset()
			imageCounter.Commit(info)
			sr.Stop(nil)
			return
		}
		if err := helper.ResponseChunkData(c, streamResponse, data); err != nil {
			failed = true
			sr.Stop(err)
			return
		}
		if hasOutput {
			info.StreamOutputDelivered = true
		}
		if streamResponse.Type == "response.completed" || streamResponse.Type == "response.done" || streamResponse.Type == "response.incomplete" {
			info.StreamTerminal = true
		}

		switch streamResponse.Type {
		case "response.completed", "response.done":
			if streamResponse.Response != nil {
				if !imageCommitted {
					if relaycommon.IsNonBillableResponsesStatus(streamResponse.Response.Status) {
						imageCounter.Reset()
						imageCounter.Commit(info)
						imageCommitted = true
					} else {
						for i := range streamResponse.Response.Output {
							idx := i
							imageCounter.Observe(&streamResponse.Response.Output[i], &idx)
						}
						imageCounter.Commit(info)
						imageCommitted = true
					}
				}
			} else if !imageCommitted {
				imageCounter.Commit(info)
				imageCommitted = true
			}
		case "response.incomplete":
			if !imageCommitted {
				imageCounter.Reset()
				imageCounter.Commit(info)
				imageCommitted = true
			}
		case "response.output_text.delta", "response.reasoning_text.delta", "response.reasoning_summary_text.delta", "response.function_call_arguments.delta", "response.refusal.delta":
			// 处理输出文本
			responseTextBuilder.WriteString(streamResponse.Delta)
		case dto.ResponsesOutputTypeItemDone:
			if streamResponse.Item != nil && streamResponse.Item.Type == dto.ResponsesOutputTypeImageGenerationCall && !imageCommitted {
				imageCounter.Observe(streamResponse.Item, streamResponse.OutputIndex)
			}
		}
	})

	tools.commit(info)
	if usage.CompletionTokens == 0 {
		// 计算输出文本的 token 数量
		tempStr := responseTextBuilder.String()
		if len(tempStr) > 0 {
			// 非正常结束，使用输出文本的 token 数量
			completionTokens := service.CountTextToken(tempStr, info.UpstreamModelName)
			usage.CompletionTokens = completionTokens
		}
	}

	if usage.PromptTokens == 0 && usage.CompletionTokens != 0 {
		usage.PromptTokens = info.GetEstimatePromptTokens()
	}

	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	if usage.BillingUsage != nil {
		usage.BillingUsage = dto.CloneBillingUsageWithEstimatedCompletion(usage.BillingUsage, usage.CompletionTokens)
	}

	if err := helper.StreamFailure(c, info, failed || !info.StreamTerminal, usage); err != nil {
		return info.PartialStreamUsage, err
	}
	return usage, nil
}
