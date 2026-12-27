package openai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/logger"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	relayconstant "github.com/c1cadaBob/NexusTok/relay/constant"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"

	"github.com/samber/lo"
	"github.com/tidwall/gjson"

	"github.com/gin-gonic/gin"
)

type openAIMessageOutput struct {
	Content          json.RawMessage `json:"content"`
	ReasoningContent json.RawMessage `json:"reasoning_content"`
	Reasoning        json.RawMessage `json:"reasoning"`
	ReasoningDetails json.RawMessage `json:"reasoning_details"`
	Refusal          json.RawMessage `json:"refusal"`
	ToolCalls        json.RawMessage `json:"tool_calls"`
	FunctionCall     json.RawMessage `json:"function_call"`
	Audio            json.RawMessage `json:"audio"`
	Annotations      json.RawMessage `json:"annotations"`
	Images           json.RawMessage `json:"images"`
}

// 保留原始内容，兼容文本数组和旧版补全。
type chatStreamFrame struct {
	Choices []struct {
		Message      openAIMessageOutput `json:"message"`
		FinishReason *string             `json:"finish_reason"`
		Text         json.RawMessage     `json:"text"`
		Delta        openAIMessageOutput `json:"delta"`
	} `json:"choices"`
	Type  string          `json:"type"`
	Error json.RawMessage `json:"error"`
	Usage *dto.Usage      `json:"usage"`
}

func (m *openAIMessageOutput) hasOutput() bool {
	return hasChatContent(m.Content) || hasNonEmptyJSONValue(m.ReasoningContent) ||
		hasNonEmptyJSONValue(m.Reasoning) || hasNonEmptyJSONValue(m.ReasoningDetails) ||
		hasNonEmptyJSONValue(m.Refusal) || hasNonEmptyJSONValue(m.ToolCalls) ||
		hasNonEmptyJSONValue(m.FunctionCall) || hasNonEmptyJSONValue(m.Audio) ||
		hasNonEmptyJSONValue(m.Annotations) || hasNonEmptyJSONValue(m.Images)
}

// 空文本占位不算输出，空白字符和媒体仍是有效输出。
func hasChatContent(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		return hasNonEmptyJSONValue(raw)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := common.Unmarshal(raw, &parts); err != nil {
		return true
	}
	for _, part := range parts {
		if part.Text != "" || (part.Type != "" && part.Type != "text" && part.Type != "output_text") {
			return true
		}
	}
	return false
}

func hasNonEmptyJSONValue(raw json.RawMessage) bool {
	b := bytes.TrimSpace(raw)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) || bytes.Equal(b, []byte(`""`)) {
		return false
	}
	if len(b) >= 2 && ((b[0] == '[' && b[len(b)-1] == ']') || (b[0] == '{' && b[len(b)-1] == '}')) {
		return len(bytes.TrimSpace(b[1:len(b)-1])) > 0
	}
	return true
}

func hasOpenAIStreamOutput(data string) bool {
	var chunk chatStreamFrame
	if err := common.UnmarshalJsonStr(data, &chunk); err != nil {
		return false
	}
	for _, choice := range chunk.Choices {
		if hasNonEmptyJSONValue(choice.Text) || choice.Delta.hasOutput() || choice.Message.hasOutput() {
			return true
		}
	}
	return false
}

// 辅助函数
func HandleStreamFormat(c *gin.Context, info *relaycommon.RelayInfo, data string, forceFormat bool, thinkToContent bool) error {
	switch info.RelayFormat {
	case types.RelayFormatOpenAI:
		info.SendResponseCount++
		return sendStreamData(c, info, data, forceFormat, thinkToContent)
	case types.RelayFormatClaude:
		return handleClaudeFormat(c, data, info, nil)
	case types.RelayFormatGemini:
		// The stateful relaykit path owns its chunk counter so multi-hop and
		// direct conversions observe the same stream state semantics.
		return handleGeminiFormat(c, data, info)
	}
	return nil
}

func handleClaudeFormat(c *gin.Context, data string, info *relaycommon.RelayInfo, finalUsage *dto.Usage) error {
	state := info.EnsureClaudeConvertInfo()
	if state.Done {
		return nil
	}
	var streamResponse dto.ChatCompletionsStreamResponse
	if err := common.Unmarshal(common.StringToByteSlice(data), &streamResponse); err != nil {
		return err
	}

	if finalUsage != nil {
		// 末帧使用已按渠道归一的缓存用量，避免原始帧覆盖规范化值。
		streamResponse.Usage = finalUsage
		state.Usage = dto.MergeUsageNonZero(state.Usage, finalUsage)
	}
	// 最后一帧也可能是唯一一帧，统一在成功解码后计数。
	info.IncrSendResponseCount()
	result, err := service.ConvertStreamResponse(c, info, types.RelayFormatClaude, &streamResponse)
	if err != nil {
		return err
	}
	claudeResponses, ok := result.Value.([]*dto.ClaudeResponse)
	if !ok {
		return fmt.Errorf("expected Claude stream responses, got %T", result.Value)
	}
	for _, resp := range claudeResponses {
		if resp.Type == "error" {
			return fmt.Errorf("Claude 流式转换失败")
		}
		if err := helper.ClaudeData(c, *resp); err != nil {
			return err
		}
	}
	return nil
}

func handleGeminiFormat(c *gin.Context, data string, info *relaycommon.RelayInfo) error {
	var streamResponse dto.ChatCompletionsStreamResponse
	if err := common.Unmarshal(common.StringToByteSlice(data), &streamResponse); err != nil {
		logger.LogError(c, "failed to unmarshal stream response: "+err.Error())
		return err
	}

	state, err := chatToGeminiStreamState(info, &streamResponse)
	if err != nil {
		return err
	}
	results, err := service.ConvertStreamResponseChunk(c, info, state, &streamResponse)
	if err != nil {
		return err
	}
	return sendGeminiStreamResults(c, results)
}

func chatToGeminiStreamState(info *relaycommon.RelayInfo, streamResponse *dto.ChatCompletionsStreamResponse) (*relayconvert.ResponseStreamState, error) {
	if info != nil && info.ChatToGeminiStreamState != nil {
		state, ok := info.ChatToGeminiStreamState.(*relayconvert.ResponseStreamState)
		if !ok || state == nil {
			return nil, fmt.Errorf("invalid Chat-to-Gemini stream state %T", info.ChatToGeminiStreamState)
		}
		return state, nil
	}

	state, err := relayconvert.NewResponseStreamState(types.RelayFormatOpenAI, types.RelayFormatGemini, relayconvert.ResponseStreamOptions{
		ID:      streamResponse.Id,
		Model:   streamResponse.Model,
		Created: streamResponse.Created,
	})
	if err != nil {
		return nil, err
	}
	if info != nil {
		info.ChatToGeminiStreamState = state
	}
	return state, nil
}

func sendGeminiStreamResults(c *gin.Context, results []relayconvert.ResponseResult) error {
	for _, result := range results {
		geminiResponse, ok := result.Value.(*dto.GeminiChatResponse)
		if !ok {
			return fmt.Errorf("expected Gemini stream response, got %T", result.Value)
		}
		if geminiResponse == nil {
			continue
		}
		data, err := common.Marshal(geminiResponse)
		if err != nil {
			logger.LogError(c, "failed to marshal gemini response: "+err.Error())
			return err
		}
		if err := helper.StringData(c, string(data)); err != nil {
			return err
		}
	}
	return nil
}

func ProcessStreamResponse(streamResponse dto.ChatCompletionsStreamResponse, responseTextBuilder *strings.Builder, toolCount *int) error {
	for _, choice := range streamResponse.Choices {
		responseTextBuilder.WriteString(choice.Delta.GetContentString())
		responseTextBuilder.WriteString(choice.Delta.GetReasoningContent())
		if choice.Delta.ToolCalls != nil {
			if len(choice.Delta.ToolCalls) > *toolCount {
				*toolCount = len(choice.Delta.ToolCalls)
			}
			for _, tool := range choice.Delta.ToolCalls {
				responseTextBuilder.WriteString(tool.Function.Name)
				responseTextBuilder.WriteString(tool.Function.Arguments)
			}
		}
	}
	return nil
}

func processTokenData(relayMode int, data string, responseTextBuilder *strings.Builder, toolCount *int) error {
	switch relayMode {
	case relayconstant.RelayModeChatCompletions:
		var streamResponse dto.ChatCompletionsStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResponse); err != nil {
			return err
		}
		return ProcessStreamResponse(streamResponse, responseTextBuilder, toolCount)
	case relayconstant.RelayModeCompletions:
		var streamResponse dto.CompletionsStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResponse); err != nil {
			return err
		}
		processCompletionsStreamResponse(streamResponse, responseTextBuilder)
	}
	return nil
}

func processCompletionsStreamResponse(streamResponse dto.CompletionsStreamResponse, responseTextBuilder *strings.Builder) {
	for _, choice := range streamResponse.Choices {
		responseTextBuilder.WriteString(choice.Text)
	}
}

func handleLastResponse(lastStreamData string, responseId *string, createAt *int64,
	systemFingerprint *string, model *string, usage **dto.Usage,
	containStreamUsage *bool, info *relaycommon.RelayInfo,
	shouldSendLastResp *bool) error {

	var lastStreamResponse dto.ChatCompletionsStreamResponse
	if err := common.Unmarshal(common.StringToByteSlice(lastStreamData), &lastStreamResponse); err != nil {
		return err
	}

	*responseId = lastStreamResponse.Id
	*createAt = lastStreamResponse.Created
	*systemFingerprint = lastStreamResponse.GetSystemFingerprint()
	*model = lastStreamResponse.Model

	if service.ValidUsage(lastStreamResponse.Usage) {
		*containStreamUsage = true
		*usage = dto.MergeUsageNonZero(*usage, lastStreamResponse.Usage)
		if !info.ShouldIncludeUsage {
			*shouldSendLastResp = lo.SomeBy(lastStreamResponse.Choices, func(choice dto.ChatCompletionsStreamResponseChoice) bool {
				return choice.Delta.GetContentString() != "" || choice.Delta.GetReasoningContent() != ""
			})
		}
	}

	return nil
}

func HandleFinalResponse(c *gin.Context, info *relaycommon.RelayInfo, lastStreamData string,
	responseId string, createAt int64, model string, systemFingerprint string,
	usage *dto.Usage, containStreamUsage bool) error {

	switch info.RelayFormat {
	case types.RelayFormatOpenAI:
		if info.ShouldIncludeUsage && !containStreamUsage {
			response := helper.GenerateFinalUsageResponse(responseId, createAt, model, *usage)
			response.SetSystemFingerprint(systemFingerprint)
			if err := helper.ObjectData(c, response); err != nil {
				return err
			}
		}
		helper.Done(c)

	case types.RelayFormatClaude:
		if err := handleClaudeFormat(c, lastStreamData, info, usage); err != nil {
			return err
		}
		for _, event := range relayconvert.FinalizeStreamResponseOpenAI2Claude(info) {
			if event.Type == "error" {
				return fmt.Errorf("Claude 工具参数不完整")
			}
			if err := helper.ClaudeData(c, *event); err != nil {
				return err
			}
		}

	case types.RelayFormatGemini:
		var streamResponse dto.ChatCompletionsStreamResponse
		if err := common.Unmarshal(common.StringToByteSlice(lastStreamData), &streamResponse); err != nil {
			return err
		}

		state, err := chatToGeminiStreamState(info, &streamResponse)
		if err != nil {
			return err
		}
		state.SetUsage(usage)

		results, err := service.ConvertStreamResponseChunk(c, info, state, &streamResponse)
		if err != nil {
			return err
		}
		if err := sendGeminiStreamResults(c, results); err != nil {
			return err
		}

		results, err = service.FinalizeStreamResponse(c, info, state)
		if err != nil {
			return err
		}
		if err := sendGeminiStreamResults(c, results); err != nil {
			return err
		}
	}
	return nil
}

// 兼容网关有时只返回顶层 error，没有标准的事件类型。
func decodeResponsesFrame(data string, event *dto.ResponsesStreamResponse) error {
	frame := struct {
		*dto.ResponsesStreamResponse
		Error json.RawMessage `json:"error"`
	}{ResponsesStreamResponse: event}
	if err := common.UnmarshalJsonStr(data, &frame); err != nil {
		return err
	}
	if hasNonEmptyJSONValue(frame.Error) {
		event.Type = "error"
	}
	return nil
}

// 兼容网关可能同时返回两种缓存字段，取有效计数优先于另一组的零占位。
func reportedCacheRead(raw gjson.Result) gjson.Result {
	var reported gjson.Result
	for _, path := range []string{"prompt_tokens_details.cached_tokens", "input_tokens_details.cached_tokens", "prompt_cache_hit_tokens", "cached_tokens"} {
		if value := raw.Get(path); value.Type == gjson.Number {
			reported = value
			if value.Num > 0 {
				break
			}
		}
	}
	return reported
}

func clearCacheRead(u *dto.Usage) {
	u.PromptTokensDetails.CachedTokens = 0
	u.PromptCacheHitTokens = 0
	if u.InputTokensDetails != nil {
		u.InputTokensDetails.CachedTokens = 0
	}
}

// Responses 的输出细分可能只出现在原生计费快照中，缺少总数时仍能证明产生了输出。
func observeOutputDetails(u *dto.Usage, raw gjson.Result) {
	if details := raw.Get("output_tokens_details"); details.IsObject() {
		var output dto.OutputTokenDetails
		if common.UnmarshalJsonStr(details.Raw, &output) == nil {
			dto.MergeUsageNonZero(u, &dto.Usage{CompletionTokenDetails: output})
		}
	}
}

// 合并原始快照，保留显式的零缓存。不能让转换器生成的用量覆盖实际输入。
func observeOpenAIUsage(info *relaycommon.RelayInfo, u *dto.Usage, raw gjson.Result) {
	if u == nil {
		return
	}
	g := &info.Generation
	if u.PromptTokens == 0 {
		u.PromptTokens = u.InputTokens
	}
	if u.CompletionTokens == 0 {
		u.CompletionTokens = u.OutputTokens
	}
	observeOutputDetails(u, raw)
	native := raw.Get("billing_usage.openai_usage")
	if b := u.BillingUsage; b != nil && b.OpenAIUsage != nil {
		observeOutputDetails(b.OpenAIUsage, native)
	}
	g.Usage = dto.MergeUsageNonZero(g.Usage, u)
	if value := reportedCacheRead(raw); value.Exists() {
		g.CacheReadCleared = value.Num == 0 && u.PromptTokensDetails.CachedTokens == 0 && u.PromptCacheHitTokens == 0
		if g.CacheReadCleared {
			clearCacheRead(g.Usage)
		}
	}
	if b := g.Usage.BillingUsage; b == nil || b.OpenAIUsage == nil {
		g.NativeInputReported, g.NativeCacheReported = false, false
	} else if native.IsObject() {
		g.NativeInputReported = g.NativeInputReported || native.Get("input_tokens").Type == gjson.Number || native.Get("prompt_tokens").Type == gjson.Number
		if cache := reportedCacheRead(native); cache.Exists() {
			g.NativeCacheReported = true
			if cache.Num == 0 {
				clearCacheRead(b.OpenAIUsage)
			}
		}
	}
}

// 原生 Chat 与转 Responses 的非流式请求共用计费快照和工具计数。
func observeChatResponse(info *relaycommon.RelayInfo, raw []byte, response *dto.OpenAITextResponse) {
	ObserveChat(info, string(raw), false)
	service.EstimateForwardedOutput(info, func() string {
		var text strings.Builder
		for _, choice := range response.Choices {
			text.WriteString(choice.Message.StringContent())
			text.WriteString(choice.Message.GetReasoningContent())
		}
		return text.String()
	})
	for _, choice := range response.Choices {
		for _, tool := range choice.Message.ParseToolCalls() {
			info.CountBillableToolCallOnce(dto.BuildInCallFunctionCall, tool.Function.Name, tool.ID)
		}
	}
}

// ObserveChat 先于流式转换与错误返回观察原始响应，不把角色和纯用量帧记为已交付。
func ObserveChat(info *relaycommon.RelayInfo, data string, stream bool) (failed bool, err error) {
	finished := false
	var frame chatStreamFrame
	if err := common.UnmarshalJsonStr(data, &frame); err != nil {
		return false, err
	}
	if frame.Usage != nil {
		if info.HasChannelMeta() {
			applyUsagePostProcessing(info, frame.Usage, common.StringToByteSlice(data))
		}
		observeOpenAIUsage(info, frame.Usage, gjson.Get(data, "usage"))
	}
	failed = frame.Type == "error" || hasNonEmptyJSONValue(frame.Error)
	for _, choice := range frame.Choices {
		if hasNonEmptyJSONValue(choice.Text) || choice.Delta.hasOutput() || choice.Message.hasOutput() {
			info.Generation.HasOutput = true
		}
		if choice.FinishReason != nil {
			switch *choice.FinishReason {
			case "":
			case "error", "failed":
				failed = true
			case "content_filter":
				info.Generation.Rejected = true
				finished = true
			default:
				finished = true
			}
		}
	}
	if stream && finished {
		info.StreamTerminal = true
	}
	if !stream || failed {
		info.Generation.Unfinished = failed || !finished
	}
	return failed, nil
}
