package gemini

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/c1cadaBob/NexusTok/relay/channel/openai"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	relaymode "github.com/c1cadaBob/NexusTok/relay/constant"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func buildUsageFromGeminiMetadata(metadata *dto.GeminiUsageMetadata, fallbackPromptTokens int) dto.Usage {
	usage := relayconvert.UsageFromGeminiMetadata(metadata, fallbackPromptTokens)
	if usage == nil {
		return dto.Usage{}
	}
	return *usage
}

func attachEstimatedGeminiBillingUsage(usage *dto.Usage) *dto.Usage {
	if usage != nil && usage.BillingUsage == nil {
		usage.BillingUsage = dto.NewEstimatedGeminiChatBillingUsage(usage)
	}
	return usage
}

// 上游已报告输出量时直接采用。缺量时沿用文本优先策略，只有没有文本令牌才估算媒体。
func patchGeminiZeroCompletionUsage(c *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage, responseText string, media geminiInlineOutput) {
	if usage.CompletionTokens != 0 || (responseText == "" && media.images == 0 && media.audio == 0) {
		return
	}
	estimated := service.ResponseText2Usage(c, responseText, info.UpstreamModelName, usage.PromptTokens)
	usage.CompletionTokens = estimated.CompletionTokens
	useMedia := usage.CompletionTokens == 0 && (media.images > 0 || media.audio > 0)
	if useMedia {
		// 先汇总所有分片的时长再向上取整，不能按片收取最低一枚令牌。
		seconds, remainder := media.audio/time.Second, media.audio%time.Second
		audio, clamp := common.QuotaFromFloatChecked(float64(seconds)*25 + float64((remainder*25+time.Second-1)/time.Second))
		if info.QuotaClamp == nil {
			info.QuotaClamp = clamp
		}
		usage.CompletionTokenDetails.AudioTokens = audio
		usage.CompletionTokens, clamp = common.QuotaFromFloatChecked(float64(media.images)*1400 + float64(audio))
		if info.QuotaClamp == nil {
			info.QuotaClamp = clamp
		}
	}
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	if usage.BillingUsage == nil {
		attachEstimatedGeminiBillingUsage(usage)
		return
	}
	// 保留缓存、输入模态和原始响应，避免结算时再次叠加过期的音频明细。
	usage.BillingUsage = dto.CloneBillingUsageWithEstimatedCompletion(usage.BillingUsage, usage.CompletionTokens)
	if metadata := usage.BillingUsage.GeminiUsageMetadata; useMedia && metadata != nil {
		metadata.CandidatesTokensDetails = slices.DeleteFunc(metadata.CandidatesTokensDetails, func(detail dto.GeminiPromptTokensDetails) bool {
			return strings.EqualFold(strings.TrimSpace(detail.Modality), "AUDIO")
		})
		if audio := usage.CompletionTokenDetails.AudioTokens; audio > 0 {
			metadata.CandidatesTokensDetails = append(metadata.CandidatesTokensDetails, dto.GeminiPromptTokensDetails{Modality: "AUDIO", TokenCount: audio})
		}
	}
}

func geminiResponseUsageText(response *dto.GeminiChatResponse) string {
	if response == nil {
		return ""
	}
	var text strings.Builder
	for _, candidate := range response.Candidates {
		for _, part := range candidate.Content.Parts {
			if part.Text != "" {
				text.WriteString(part.Text)
			}
		}
	}
	return text.String()
}

func markGeminiGoogleSearchCall(c *gin.Context, response *dto.GeminiChatResponse) {
	if c == nil || response == nil {
		return
	}
	for _, candidate := range response.Candidates {
		if candidate.GroundingMetadata != nil && len(candidate.GroundingMetadata.WebSearchQueries) > 0 {
			c.Set("gemini_google_search_call", true)
			return
		}
	}
}

func countGeminiBillableFunctionCalls(info *relaycommon.RelayInfo, response *dto.GeminiChatResponse) {
	if info == nil || response == nil {
		return
	}
	for _, candidate := range response.Candidates {
		for _, part := range candidate.Content.Parts {
			if part.FunctionCall == nil {
				continue
			}
			if part.FunctionCall.WillContinue != nil && *part.FunctionCall.WillContinue {
				continue
			}
			info.CountBillableToolCallOnce(dto.BuildInCallFunctionCall, part.FunctionCall.FunctionName, part.FunctionCall.ID)
		}
	}
}

// 协议转换可能丢弃候选内容，只有原生接口显式按张计费才使用全部成品图。
func billsGeminiImages(info *relaycommon.RelayInfo) bool {
	return info.RelayMode == relaymode.RelayModeGemini && info.TieredBillingSnapshot != nil && info.TieredBillingSnapshot.EstimatedImageCount > 0
}

func geminiPartHasOutput(part dto.GeminiPart) bool {
	return part.Text != "" || part.FunctionCall != nil || part.FunctionResponse != nil ||
		part.InlineData != nil && strings.TrimSpace(part.InlineData.Data) != "" ||
		part.FileData != nil && part.FileData.FileUri != "" ||
		part.ExecutableCode != nil && part.ExecutableCode.Code != "" ||
		part.CodeExecutionResult != nil && (part.CodeExecutionResult.Output != "" || part.CodeExecutionResult.Outcome != "")
}

func observeGeminiGeneration(info *relaycommon.RelayInfo, response *dto.GeminiChatResponse) {
	g := &info.Generation
	if feedback := response.PromptFeedback; feedback != nil && feedback.BlockReason != nil && *feedback.BlockReason != "" {
		g.Rejected = true
	}
	for _, candidate := range response.Candidates {
		g.HasOutput = g.HasOutput || slices.ContainsFunc(candidate.Content.Parts, geminiPartHasOutput)
		if candidate.FinishReason == nil {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(*candidate.FinishReason)) {
		case "", "FINISH_REASON_UNSPECIFIED", "MALFORMED_FUNCTION_CALL", "MALFORMED_RESPONSE", "NO_IMAGE", "IMAGE_OTHER", "UNEXPECTED_TOOL_CALL":
			continue
		case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "IMAGE_SAFETY", "IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION":
			g.Rejected = true
		}
		info.StreamTerminal = true
	}
	g.Unfinished = !info.StreamTerminal
}

func buildUsageFromGeminiResponse(c *gin.Context, info *relaycommon.RelayInfo, response *dto.GeminiChatResponse) dto.Usage {
	observeGeminiGeneration(info, response)
	usage := dto.Usage{PromptTokens: info.GetEstimatePromptTokens()}
	if metadata := response.GetUsageMetadata(); dto.HasGeminiUsageMetadataTokens(metadata) {
		usage = buildUsageFromGeminiMetadata(metadata, info.GetEstimatePromptTokens())
	}
	var media geminiInlineOutput
	perImage := billsGeminiImages(info)
	if usage.CompletionTokens == 0 || perImage {
		media.observe(response)
	}
	if perImage {
		info.UpdateImageCount(media.rendered)
	}
	if usage.CompletionTokens == 0 {
		patchGeminiZeroCompletionUsage(c, info, &usage, geminiResponseUsageText(response), media)
	}
	if usage.BillingUsage == nil {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
		common.SetContextKey(c, constant.ContextKeyLocalCountTokens, true)
		attachEstimatedGeminiBillingUsage(&usage)
	}
	return usage
}

const geminiAudioLimit = (common.MaxQuota/25 + 1) * time.Second

type geminiInlineOutput struct {
	images   int
	rendered int64
	audio    time.Duration
}

func (o *geminiInlineOutput) observe(response *dto.GeminiChatResponse) {
	if response == nil {
		return
	}
	for _, candidate := range response.Candidates {
		for _, part := range candidate.Content.Parts {
			data := part.InlineData
			if data == nil || strings.TrimSpace(data.Data) == "" {
				continue
			}
			kind, params, err := mime.ParseMediaType(data.MimeType)
			if err != nil {
				continue
			}
			if strings.HasPrefix(kind, "image/") {
				o.images++
				if !part.Thought && kind != "image/*" {
					o.rendered++
				}
				continue
			}
			if kind == "audio/l16" || kind == "audio/pcm" {
				// 时长超过令牌可表示上界时只保留触发饱和审计所需的长度。
				o.audio += min(geminiAudioLimit-o.audio, geminiPCMDuration(params, data.Data))
			}
		}
	}
}

// 仅对可验证的 16 位 PCM 完整采样帧估时。流式解码避免复制整段音频。
func geminiPCMDuration(params map[string]string, data string) time.Duration {
	rate, err := strconv.Atoi(params["rate"])
	if err != nil || rate < 8000 || rate > 192000 {
		return 0
	}
	channels := 1
	if value, ok := params["channels"]; ok {
		channels, err = strconv.Atoi(value)
		if err != nil || channels < 1 || channels > 8 {
			return 0
		}
	}
	size, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding.Strict(), strings.NewReader(data)))
	frame := int64(channels * 2)
	if err != nil || size == 0 || size%frame != 0 {
		return 0
	}
	perSecond := int64(rate) * frame

	if size/perSecond >= int64(geminiAudioLimit/time.Second) {
		return geminiAudioLimit
	}
	return time.Duration(size/perSecond)*time.Second + time.Duration(size%perSecond)*time.Second/time.Duration(perSecond)
}

func responseGeminiChat2OpenAI(c *gin.Context, response *dto.GeminiChatResponse) *dto.OpenAITextResponse {
	return relayconvert.ResponseGeminiChat2OpenAI(helper.GetResponseID(c), common.GetTimestamp(), response)
}

func streamResponseGeminiChat2OpenAI(geminiResponse *dto.GeminiChatResponse) (*dto.ChatCompletionsStreamResponse, bool) {
	return relayconvert.StreamResponseGeminiChat2OpenAI(geminiResponse)
}

func handleStream(c *gin.Context, info *relaycommon.RelayInfo, resp *dto.ChatCompletionsStreamResponse) error {
	streamData, err := common.Marshal(resp)
	if err != nil {
		return fmt.Errorf("failed to marshal stream response: %w", err)
	}
	err = openai.HandleStreamFormat(c, info, string(streamData), info.ChannelSetting.ForceFormat, info.ChannelSetting.ThinkingToContent)
	if err != nil {
		return fmt.Errorf("failed to handle stream format: %w", err)
	}
	return nil
}

func handleFinalStream(c *gin.Context, info *relaycommon.RelayInfo, resp *dto.ChatCompletionsStreamResponse) error {
	streamData, err := common.Marshal(resp)
	if err != nil {
		return fmt.Errorf("failed to marshal stream response: %w", err)
	}
	return openai.HandleFinalResponse(c, info, string(streamData), resp.Id, resp.Created, resp.Model, resp.GetSystemFingerprint(), resp.Usage, false)
}

func geminiStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response, callback func(data string, geminiResponse *dto.GeminiChatResponse) bool) (*dto.Usage, *types.NewAPIError) {
	var usage = &dto.Usage{}
	var media geminiInlineOutput
	var hasBillableUsageMetadata bool
	var failed, received, finished bool
	perImage := billsGeminiImages(info)
	var accumulatedUsageMetadata *dto.GeminiUsageMetadata
	responseText := strings.Builder{}

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		// GeminiChatResponse 的自定义解码不会保留顶层错误。
		var envelope struct {
			Error *json.RawMessage `json:"error"`
		}
		var geminiResponse dto.GeminiChatResponse
		if err := common.UnmarshalJsonStr(data, &envelope); err != nil {
			failed = true
			sr.Stop(errors.New("Gemini 返回错误事件或无效数据"))
			return
		}
		if err := common.UnmarshalJsonStr(data, &geminiResponse); err != nil {
			failed = true
			sr.Stop(errors.New("Gemini 流式响应解析失败"))
			return
		}
		received = true
		observeGeminiGeneration(info, &geminiResponse)
		if len(geminiResponse.Candidates) == 0 && geminiResponse.PromptFeedback != nil && geminiResponse.PromptFeedback.BlockReason != nil {
			common.SetContextKey(c, constant.ContextKeyAdminRejectReason, fmt.Sprintf("gemini_block_reason=%s", *geminiResponse.PromptFeedback.BlockReason))
		}

		// 更新使用量统计
		if metadata := geminiResponse.GetUsageMetadata(); dto.HasGeminiUsageMetadataTokens(metadata) {
			accumulatedUsageMetadata = dto.MergeGeminiUsageMetadataNonZero(accumulatedUsageMetadata, metadata)
			mappedUsage := buildUsageFromGeminiMetadata(accumulatedUsageMetadata, info.GetEstimatePromptTokens())
			*usage = mappedUsage
			hasBillableUsageMetadata = true
		}

		if envelope.Error != nil {
			failed = true
			sr.Stop(errors.New("Gemini 返回错误事件"))
			return
		}
		before := c.GetInt("stream_frames_sent")
		if !callback(data, &geminiResponse) {
			failed = true
			sr.Stop(errors.New("Gemini 流式响应转发失败"))
			return
		}

		sent := c.GetInt("stream_frames_sent") > before
		markGeminiGoogleSearchCall(c, &geminiResponse)
		countGeminiBillableFunctionCalls(info, &geminiResponse)

		if usage.CompletionTokens == 0 || perImage {
			media.observe(&geminiResponse)
		}
		// 写入成功才可触发部分结算，纯用量帧不计入输出。
		for _, candidate := range geminiResponse.Candidates {
			if reason := candidate.FinishReason; reason != nil && strings.EqualFold(strings.TrimSpace(*reason), "STOP") {
				finished = true
			}
			for _, part := range candidate.Content.Parts {
				if sent && geminiPartHasOutput(part) {
					info.StreamOutputDelivered = true
				}
				if part.Text != "" {
					responseText.WriteString(part.Text)
				}
			}
		}
	})

	if !hasBillableUsageMetadata && received {
		usage.PromptTokens = info.GetEstimatePromptTokens()
		usage.TotalTokens = usage.PromptTokens
		common.SetContextKey(c, constant.ContextKeyLocalCountTokens, true)
	}
	patchGeminiZeroCompletionUsage(c, info, usage, responseText.String(), media)
	attachEstimatedGeminiBillingUsage(usage)

	if perImage {
		// 扫描器可能早于下游写入收到结束标记。异常结束只允许按已交付的更多成品补差。
		end := info.StreamStatus
		complete := end != nil && (end.EndReason == relaycommon.StreamEndReasonDone || end.EndReason == relaycommon.StreamEndReasonEOF && finished)
		canReduce := complete && !failed && !end.HasErrors() && !helper.DownstreamClosed(c)
		if canReduce || media.rendered > int64(info.TieredBillingSnapshot.EstimatedImageCount) {
			info.UpdateImageCount(media.rendered)
		}
	}

	// Gemini 原生协议允许最后一帧后自然 EOF。空流、读取异常和写入失败均不能补成功尾帧。
	if failure := helper.StreamFailure(c, info, failed || !received, usage); failure != nil {
		if !info.StreamOutputDelivered && hasBillableUsageMetadata {
			rawUsage := buildUsageFromGeminiMetadata(accumulatedUsageMetadata, 0)
			info.Generation.Usage = &rawUsage
		}
		return info.PartialStreamUsage, failure
	}
	return usage, nil
}

func GeminiChatStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	id := helper.GetResponseID(c)
	createAt := common.GetTimestamp()
	finishReason := constant.FinishReasonStop
	sawToolCall := false
	finishEmitted := false
	toolCallIndexByChoice := make(map[int]map[string]int)
	nextToolCallIndexByChoice := make(map[int]int)

	usage, err := geminiStreamHandler(c, info, resp, func(data string, geminiResponse *dto.GeminiChatResponse) bool {
		response, isStop := streamResponseGeminiChat2OpenAI(geminiResponse)

		response.Id = id
		response.Created = createAt
		response.Model = info.UpstreamModelName

		hasUpstreamFinish := isStop
		upstreamNonStopReason := ""
		hasDelta := false
		for choiceIdx := range response.Choices {
			choice := &response.Choices[choiceIdx]
			if choice.FinishReason != nil && *choice.FinishReason != "" {
				hasUpstreamFinish = true
				if upstreamNonStopReason == "" {
					upstreamNonStopReason = *choice.FinishReason
				}
				choice.FinishReason = nil
			}
			choiceKey := choice.Index
			if len(choice.Delta.ToolCalls) > 0 {
				sawToolCall = true
			}
			for toolIdx := range choice.Delta.ToolCalls {
				tool := &choice.Delta.ToolCalls[toolIdx]
				if tool.ID == "" {
					continue
				}
				m := toolCallIndexByChoice[choiceKey]
				if m == nil {
					m = make(map[string]int)
					toolCallIndexByChoice[choiceKey] = m
				}
				if idx, ok := m[tool.ID]; ok {
					tool.SetIndex(idx)
					continue
				}
				idx := nextToolCallIndexByChoice[choiceKey]
				nextToolCallIndexByChoice[choiceKey] = idx + 1
				m[tool.ID] = idx
				tool.SetIndex(idx)
			}
			if choice.Delta.GetContentString() != "" ||
				choice.Delta.GetReasoningContent() != "" ||
				len(choice.Delta.ToolCalls) > 0 ||
				len(choice.Delta.Annotations) > 0 {
				hasDelta = true
			}
		}

		if upstreamNonStopReason != "" {
			finishReason = upstreamNonStopReason
		} else if sawToolCall && finishReason == constant.FinishReasonStop {
			finishReason = constant.FinishReasonToolCalls
		}

		logger.LogDebug(c, "info.SendResponseCount = %d", info.SendResponseCount)
		if info.SendResponseCount == 0 && (hasDelta || hasUpstreamFinish) {
			// send first response
			emptyResponse := helper.GenerateStartEmptyResponse(id, createAt, info.UpstreamModelName, nil)
			// Claude message_start is emitted from this first OpenAI chunk.
			// Carry upstream usage when the current Gemini frame provided it.
			emptyResponse.Usage = response.Usage
			if response.IsToolCall() {
				if len(emptyResponse.Choices) > 0 && len(response.Choices) > 0 {
					toolCalls := response.Choices[0].Delta.ToolCalls
					copiedToolCalls := make([]dto.ToolCallResponse, len(toolCalls))
					for idx := range toolCalls {
						copiedToolCalls[idx] = toolCalls[idx]
						copiedToolCalls[idx].Function.Arguments = ""
					}
					emptyResponse.Choices[0].Delta.ToolCalls = copiedToolCalls
				}
				err := handleStream(c, info, emptyResponse)
				if err != nil {
					return false
				}
				response.ClearToolCalls()
			} else {
				err := handleStream(c, info, emptyResponse)
				if err != nil {
					return false
				}
			}
		}

		if hasDelta && !finishEmitted {
			err := handleStream(c, info, response)
			if err != nil {
				return false
			}
		}
		if hasUpstreamFinish && !finishEmitted {
			if info.RelayFormat != types.RelayFormatClaude {
				if err := handleStream(c, info, helper.GenerateStopResponse(id, createAt, info.UpstreamModelName, finishReason)); err != nil {
					return false
				}
				finishEmitted = true
			}
		}
		return true
	})

	if err != nil {
		return usage, err
	}

	if info.RelayFormat != types.RelayFormatClaude && info.SendResponseCount > 0 && !finishEmitted {
		if err := handleStream(c, info, helper.GenerateStopResponse(id, createAt, info.UpstreamModelName, finishReason)); err != nil {
			return usage, helper.StreamFailure(c, info, true, usage)
		}
	}

	response := helper.GenerateFinalUsageResponse(id, createAt, info.UpstreamModelName, *usage)
	if info.RelayFormat == types.RelayFormatClaude && info.ClaudeConvertInfo != nil && !info.ClaudeConvertInfo.Done {
		response = helper.GenerateStopResponse(id, createAt, info.UpstreamModelName, finishReason)
		response.Usage = usage
	}
	handleErr := handleFinalStream(c, info, response)
	return usage, helper.StreamFailure(c, info, handleErr != nil, usage)
}

func GeminiChatHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	service.CloseResponseBodyGracefully(resp)
	logger.LogDebug(c, "Gemini response body: %s", responseBody)
	var geminiResponse dto.GeminiChatResponse
	err = common.Unmarshal(responseBody, &geminiResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	markGeminiGoogleSearchCall(c, &geminiResponse)
	countGeminiBillableFunctionCalls(info, &geminiResponse)
	if len(geminiResponse.Candidates) == 0 {
		usage := buildUsageFromGeminiResponse(c, info, &geminiResponse)

		var newAPIError *types.NewAPIError
		if geminiResponse.PromptFeedback != nil && geminiResponse.PromptFeedback.BlockReason != nil {
			common.SetContextKey(c, constant.ContextKeyAdminRejectReason, fmt.Sprintf("gemini_block_reason=%s", *geminiResponse.PromptFeedback.BlockReason))
			newAPIError = types.NewOpenAIError(
				errors.New("request blocked by Gemini API: "+*geminiResponse.PromptFeedback.BlockReason),
				types.ErrorCodePromptBlocked,
				http.StatusBadRequest,
			)
		} else {
			common.SetContextKey(c, constant.ContextKeyAdminRejectReason, "gemini_empty_candidates")
			newAPIError = types.NewOpenAIError(
				errors.New("empty response from Gemini API"),
				types.ErrorCodeEmptyResponse,
				http.StatusInternalServerError,
			)
		}

		service.ResetStatusCode(newAPIError, c.GetString("status_code_mapping"))

		switch info.RelayFormat {
		case types.RelayFormatClaude:
			c.JSON(newAPIError.StatusCode, gin.H{
				"type":  "error",
				"error": newAPIError.ToClaudeError(),
			})
		default:
			c.JSON(newAPIError.StatusCode, gin.H{
				"error": newAPIError.ToOpenAIError(),
			})
		}
		return &usage, nil
	}
	fullTextResponse := responseGeminiChat2OpenAI(c, &geminiResponse)
	fullTextResponse.Model = info.UpstreamModelName
	usage := buildUsageFromGeminiResponse(c, info, &geminiResponse)

	fullTextResponse.Usage = usage

	switch info.RelayFormat {
	case types.RelayFormatOpenAI:
		responseBody, err = common.Marshal(fullTextResponse)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
		}
	case types.RelayFormatClaude:
		convertResult, err := service.ConvertResponse(c, info, types.RelayFormatClaude, fullTextResponse)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
		}
		claudeRespStr, err := common.Marshal(convertResult.Value)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
		}
		responseBody = claudeRespStr
	case types.RelayFormatGemini:
		break
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)

	return &usage, nil
}

func geminiEmbeddingUsage(c *gin.Context, info *relaycommon.RelayInfo, body []byte) *dto.Usage {
	var prompt int
	if value := gjson.GetBytes(body, "usageMetadata.promptTokenCount"); value.Type == gjson.Number && common.UnmarshalJsonStr(value.Raw, &prompt) == nil && prompt > 0 {
		return &dto.Usage{PromptTokens: prompt, TotalTokens: prompt}
	}
	return service.ResponseText2Usage(c, "", info.UpstreamModelName, info.GetEstimatePromptTokens())
}

func GeminiEmbeddingHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, types.NewOpenAIError(readErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	var geminiResponse dto.GeminiBatchEmbeddingResponse
	if jsonErr := common.Unmarshal(responseBody, &geminiResponse); jsonErr != nil {
		return nil, types.NewOpenAIError(jsonErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	// convert to openai format response
	openAIResponse := dto.OpenAIEmbeddingResponse{
		Object: "list",
		Data:   make([]dto.OpenAIEmbeddingResponseItem, 0, len(geminiResponse.Embeddings)),
		Model:  info.UpstreamModelName,
	}

	for i, embedding := range geminiResponse.Embeddings {
		openAIResponse.Data = append(openAIResponse.Data, dto.OpenAIEmbeddingResponseItem{
			Object:    "embedding",
			Embedding: embedding.Values,
			Index:     i,
		})
	}

	usage := geminiEmbeddingUsage(c, info, responseBody)
	openAIResponse.Usage = *usage

	jsonResponse, jsonErr := common.Marshal(openAIResponse)
	if jsonErr != nil {
		return nil, types.NewOpenAIError(jsonErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	service.IOCopyBytesGracefully(c, resp, jsonResponse)
	return usage, nil
}

func GeminiImageHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	responseBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, types.NewOpenAIError(readErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	_ = resp.Body.Close()

	var geminiResponse dto.GeminiImageResponse
	if jsonErr := common.Unmarshal(responseBody, &geminiResponse); jsonErr != nil {
		return nil, types.NewOpenAIError(jsonErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	// convert to openai format response
	openAIResponse := dto.ImageResponse{
		Created: common.GetTimestamp(),
		Data:    make([]dto.ImageData, 0, len(geminiResponse.Predictions)),
	}

	for _, prediction := range geminiResponse.Predictions {
		if prediction.RaiFilteredReason != "" || strings.TrimSpace(prediction.BytesBase64Encoded) == "" {
			continue // skip filtered image
		}
		openAIResponse.Data = append(openAIResponse.Data, dto.ImageData{
			B64Json: prediction.BytesBase64Encoded,
		})
	}

	generatedImages := len(openAIResponse.Data)
	if generatedImages == 0 || generatedImages > dto.MaxImageN {
		return nil, types.NewErrorWithStatusCode(errors.New("Imagen 未返回有效数量的图片"), types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	jsonResponse, jsonErr := common.Marshal(openAIResponse)
	if jsonErr != nil {
		return nil, types.NewError(jsonErr, types.ErrorCodeBadResponseBody)
	}

	c.Writer.Header().Set("Content-Type", "application/json")
	c.Writer.WriteHeader(resp.StatusCode)
	_, _ = c.Writer.Write(jsonResponse)

	// https://github.com/google-gemini/cookbook/blob/719a27d752aac33f39de18a8d3cb42a70874917e/quickstarts/Counting_Tokens.ipynb
	// each image has fixed 258 tokens
	const imageTokens = 258
	info.UpdateImageCount(int64(generatedImages))

	usage := &dto.Usage{
		PromptTokens:     imageTokens * generatedImages, // each generated image has fixed 258 tokens
		CompletionTokens: 0,                             // image generation does not calculate completion tokens
		TotalTokens:      imageTokens * generatedImages,
	}

	return usage, nil
}

type GeminiModelsResponse struct {
	Models        []dto.GeminiModel `json:"models"`
	NextPageToken string            `json:"nextPageToken"`
}

func FetchGeminiModels(baseURL, apiKey, proxyURL string) ([]string, error) {
	client, err := service.GetHttpClientWithProxy(proxyURL)
	if err != nil {
		return nil, fmt.Errorf("创建HTTP客户端失败: %v", err)
	}

	allModels := make([]string, 0)
	nextPageToken := ""
	maxPages := 100 // Safety limit to prevent infinite loops

	for range maxPages {
		url := fmt.Sprintf("%s/v1beta/models", baseURL)
		if nextPageToken != "" {
			url = fmt.Sprintf("%s?pageToken=%s", url, nextPageToken)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		request, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("创建请求失败: %v", err)
		}

		request.Header.Set("x-goog-api-key", apiKey)

		response, err := client.Do(request)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("请求失败: %v", err)
		}

		if response.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(response.Body)
			response.Body.Close()
			cancel()
			return nil, fmt.Errorf("服务器返回错误 %d: %s", response.StatusCode, string(body))
		}

		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		cancel()
		if err != nil {
			return nil, fmt.Errorf("读取响应失败: %v", err)
		}

		var modelsResponse GeminiModelsResponse
		if err = common.Unmarshal(body, &modelsResponse); err != nil {
			return nil, fmt.Errorf("解析响应失败: %v", err)
		}

		for _, model := range modelsResponse.Models {
			modelNameValue, ok := model.Name.(string)
			if !ok {
				continue
			}
			modelName := strings.TrimPrefix(modelNameValue, "models/")
			allModels = append(allModels, modelName)
		}

		nextPageToken = modelsResponse.NextPageToken
		if nextPageToken == "" {
			break
		}
	}

	return allModels, nil
}
