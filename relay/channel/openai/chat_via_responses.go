package openai

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/logger"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func OaiResponsesToChatHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	defer service.CloseResponseBodyGracefully(resp)

	var responsesResp dto.OpenAIResponsesResponse
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}

	if err := common.Unmarshal(body, &responsesResp); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	var tools responsesToolUsage
	observeResponses(info, &tools, &dto.ResponsesStreamResponse{Response: &responsesResp}, body)
	tools.commit(info)
	if kind := responsesResp.FailureType(); kind != "" {
		return nil, types.NewErrorWithStatusCode(fmt.Errorf("上游 Responses 请求未完成 (%s)", kind), types.ErrorCodeBadResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	if oaiError := responsesResp.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}

	responseValue, usage, err := convertResponsesResponseForClient(c, info, &responsesResp)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	responseBody, err := common.Marshal(responseValue)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func OaiResponsesToChatBufferedStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	defer service.CloseResponseBodyGracefully(resp)

	accumulator := relayconvert.NewResponsesBufferedAccumulator()
	accumulator.SkipCustomToolRecovery = info.RelayFormat != types.RelayFormatOpenAI
	var finalResponse *dto.OpenAIResponsesResponse
	var tools responsesToolUsage
	defer tools.commit(info)
	var snapshots *dto.Usage
	var streamErr *types.NewAPIError

	scanner := helper.NewStreamScanner(resp.Body)
	scanner.Split(bufio.ScanLines)
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 6 || line[:5] != "data:" {
			continue
		}
		data := line[5:]
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			if data == "[DONE]" {
				break
			}
			continue
		}

		var streamResp dto.ResponsesStreamResponse
		if err := decodeResponsesFrame(data, &streamResp); err != nil {
			logger.LogError(c, "failed to unmarshal buffered responses stream event: "+err.Error())
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			break
		}
		observeResponses(info, &tools, &streamResp, common.StringToByteSlice(data))
		if streamResp.IsFailure() {
			return nil, helper.StreamFailure(c, info, true, nil)
		}
		if streamResp.Response != nil && streamResp.Response.Usage != nil {
			snapshots = dto.MergeUsageNonZero(snapshots, streamResp.Response.Usage)
			// 显式零覆盖之前的缓存命中量，省略字段则保留。
			if details := streamResp.Response.Usage.InputTokensDetails; details != nil && gjson.Get(data, "response.usage.input_tokens_details.cached_tokens").Exists() {
				if snapshots.InputTokensDetails == nil {
					snapshots.InputTokensDetails = &dto.InputTokenDetails{}
				}
				snapshots.InputTokensDetails.CachedTokens = details.CachedTokens
			}
		}
		accumulator.ProcessEvent(&streamResp)
		switch streamResp.Type {
		case "response.completed", "response.done", "response.incomplete":
			finalResponse = streamResp.Response
			if streamResp.Type == "response.incomplete" {
				if finalResponse == nil {
					finalResponse = &dto.OpenAIResponsesResponse{}
				}
				finalResponse.MarkIncomplete()
			}
		}
		if streamErr != nil || finalResponse != nil {
			break
		}
	}
	if streamErr != nil {
		info.Generation.Unfinished = true
		return nil, streamErr
	}
	if err := scanner.Err(); err != nil {
		info.Generation.Unfinished = true
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	if finalResponse == nil {
		return nil, helper.StreamFailure(c, info, true, nil)
	}
	accumulator.SupplementResponseOutput(finalResponse)
	if snapshots != nil {
		if snapshots.OutputTokens == 0 {
			text := service.ExtractOutputTextFromResponses(finalResponse)
			if text != "" {
				snapshots.OutputTokens = service.ResponseText2Usage(c, text, info.UpstreamModelName, info.GetEstimatePromptTokens()).CompletionTokens
			}
		}
		if snapshots.InputTokens > 0 || snapshots.OutputTokens > 0 {
			snapshots.TotalTokens = snapshots.InputTokens + snapshots.OutputTokens
		}
		finalResponse.Usage = snapshots
	}

	responseValue, usage, err := convertResponsesResponseForClient(c, info, finalResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	responseBody, err := common.Marshal(responseValue)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func convertResponsesResponseForClient(c *gin.Context, info *relaycommon.RelayInfo, response *dto.OpenAIResponsesResponse) (any, *dto.Usage, error) {
	if responseID := helper.GetResponseID(c); responseID != "" {
		response.ID = responseID
	}

	usage := relayconvert.UsageFromResponsesUsage(response.Usage)
	if usage == nil || usage.TotalTokens == 0 {
		text := service.ExtractOutputTextFromResponses(response)
		usage = service.ResponseText2Usage(c, text, info.UpstreamModelName, info.GetEstimatePromptTokens())
		response.Usage = relayconvert.UsageFromChatUsage(usage)
	}

	result, err := service.ConvertResponse(c, info, info.RelayFormat, response)
	if err != nil {
		return nil, nil, err
	}
	if result.Usage != nil && result.Usage.TotalTokens != 0 {
		usage = result.Usage
	}
	return result.Value, usage, nil
}

func OaiResponsesToChatStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	defer service.CloseResponseBodyGracefully(resp)

	responseId := helper.GetResponseID(c)
	createAt := time.Now().Unix()
	state, err := relayconvert.NewResponseStreamState(types.RelayFormatOpenAIResponses, info.RelayFormat, relayconvert.ResponseStreamOptions{
		ID:      responseId,
		Model:   info.UpstreamModelName,
		Created: createAt,
	})
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	streamErr := (*types.NewAPIError)(nil)

	if info.RelayFormat == types.RelayFormatClaude && info.ClaudeConvertInfo == nil {
		info.ClaudeConvertInfo = &relaycommon.ClaudeConvertInfo{LastMessagesType: relaycommon.LastMessageTypeNone}
	}

	sendGeminiResponse := func(geminiResponse *dto.GeminiChatResponse) bool {
		if geminiResponse == nil {
			return true
		}
		// 结束帧用转换前的累计快照。Gemini 单列思考，Responses 已把它计入输出。
		if u := info.Generation.Usage; u != nil && len(geminiResponse.Candidates) > 0 && geminiResponse.Candidates[0].FinishReason != nil {
			m := &geminiResponse.UsageMetadata
			if u.PromptTokens > 0 {
				m.PromptTokenCount = u.PromptTokens
			}
			m.ThoughtsTokenCount = min(u.CompletionTokens, max(0, u.CompletionTokenDetails.ReasoningTokens))
			m.CandidatesTokenCount = u.CompletionTokens - m.ThoughtsTokenCount
			m.CachedContentTokenCount = u.PromptTokensDetails.CachedTokens
			m.TotalTokenCount = max(u.TotalTokens, m.PromptTokenCount+u.CompletionTokens)
		}
		geminiResponseStr, err := common.Marshal(geminiResponse)
		if err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
			return false
		}
		if err := helper.StringData(c, string(geminiResponseStr)); err != nil {
			streamErr = types.NewError(err, types.ErrorCodeBadResponse)
			return false
		}
		return true
	}

	sendStreamResult := func(result relayconvert.ResponseResult) bool {
		switch value := result.Value.(type) {
		case dto.ChatCompletionsStreamResponse:
			if len(value.Choices) == 0 && value.Usage == nil {
				return true
			}
			if err := helper.ObjectData(c, &value); err != nil {
				streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
				return false
			}
			return true
		case *dto.ChatCompletionsStreamResponse:
			if value == nil || (len(value.Choices) == 0 && value.Usage == nil) {
				return true
			}
			if err := helper.ObjectData(c, value); err != nil {
				streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
				return false
			}
			return true
		case dto.ClaudeResponse:
			if err := helper.ClaudeData(c, value); err != nil {
				streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
				return false
			}
			return true
		case *dto.ClaudeResponse:
			if value == nil {
				return true
			}
			if err := helper.ClaudeData(c, *value); err != nil {
				streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
				return false
			}
			return true
		case dto.GeminiChatResponse:
			return sendGeminiResponse(&value)
		case *dto.GeminiChatResponse:
			return sendGeminiResponse(value)
		default:
			streamErr = types.NewOpenAIError(fmt.Errorf("unsupported converted stream response type %T", result.Value), types.ErrorCodeBadResponse, http.StatusInternalServerError)
			return false
		}
	}

	var tools responsesToolUsage
	defer tools.commit(info)
	var partial *dto.Usage
	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		if streamErr != nil {
			sr.Stop(streamErr)
			return
		}

		var streamResp dto.ResponsesStreamResponse
		if err := decodeResponsesFrame(data, &streamResp); err != nil {
			logger.LogError(c, "failed to unmarshal responses stream event: "+err.Error())
			streamErr = types.NewError(err, types.ErrorCodeBadResponseBody)
			sr.Stop(streamErr)
			return
		}

		hasOutput := observeResponses(info, &tools, &streamResp, common.StringToByteSlice(data))
		if streamResp.Response != nil && streamResp.Response.Usage != nil {
			partial = dto.MergeUsageNonZero(partial, relayconvert.NormalizeResponsesUsage(streamResp.Response.Usage))
		}
		if streamResp.IsFailure() {
			streamErr = types.NewError(fmt.Errorf("上游流式响应中断"), types.ErrorCodeBadResponse)
			sr.Stop(streamErr)
			return
		}
		if streamResp.IsTerminal() {
			info.StreamTerminal = true
		}
		before := c.GetInt("stream_frames_sent")
		results, err := service.ConvertStreamResponseChunk(c, info, state, &streamResp)
		if err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}
		for _, result := range results {
			if !sendStreamResult(result) {
				sr.Stop(streamErr)
				return
			}
		}
		if before < c.GetInt("stream_frames_sent") && hasOutput {
			info.StreamOutputDelivered = true
			info.StreamDeliveredTextBytes = len(state.UsageText())
		}
	})
	usage := dto.MergeUsageNonZero(state.Usage(), partial)
	if usage == nil || usage.TotalTokens == 0 {
		text := state.UsageText()
		if streamErr != nil || helper.DownstreamClosed(c) {
			text = text[:min(len(text), info.StreamDeliveredTextBytes)]
		}
		usage = service.ResponseText2Usage(c, text, info.UpstreamModelName, info.GetEstimatePromptTokens())
		state.SetUsage(usage)
	}
	if info.StreamOutputDelivered {
		service.EstimateForwardedOutput(info, func() string {
			text := state.UsageText()
			return text[:min(len(text), info.StreamDeliveredTextBytes)]
		})
	}
	if failure := helper.StreamFailure(c, info, streamErr != nil || !info.StreamTerminal, usage); failure != nil {
		return info.PartialStreamUsage, failure
	}

	if info.RelayFormat == types.RelayFormatClaude && info.ClaudeConvertInfo != nil {
		info.ClaudeConvertInfo.Usage = usage
	}
	finalResults, err := service.FinalizeStreamResponse(c, info, state)
	if err != nil {
		return usage, helper.StreamFailure(c, info, true, usage)
	}
	for _, result := range finalResults {
		if !sendStreamResult(result) {
			return usage, helper.StreamFailure(c, info, true, usage)
		}
	}
	if info.RelayFormat == types.RelayFormatOpenAI && info.ShouldIncludeUsage && usage != nil {
		if err := helper.ObjectData(c, helper.GenerateFinalUsageResponse(responseId, createAt, info.UpstreamModelName, *usage)); err != nil {
			return usage, helper.StreamFailure(c, info, true, usage)
		}
	}

	if info.RelayFormat == types.RelayFormatOpenAI {
		helper.Done(c)
	}
	return usage, helper.StreamFailure(c, info, false, usage)
}
