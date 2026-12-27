package claudemessages

import (
	"context"
	"fmt"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/internal/convdiag"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"slices"
	"strings"

	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/convmeta"
	kitutil "github.com/c1cadaBob/NexusTok/relaykit/relayconvert/kitutil"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/reasoning"
)

const (
	webSearchMaxUsesLow    = 1
	webSearchMaxUsesMedium = 5
	webSearchMaxUsesHigh   = 10
)

type openRouterRequestReasoning struct {
	Enabled   *bool  `json:"enabled,omitempty"`
	Effort    string `json:"effort,omitempty"`
	MaxTokens int    `json:"max_tokens,omitempty"`
	Exclude   bool   `json:"exclude,omitempty"`
}

func ClaudeMessagesRequestToOpenAIChat(ctx context.Context, claudeRequest dto.ClaudeRequest, info convmeta.Meta) (*dto.GeneralOpenAIRequest, error) {
	openAIRequest := dto.GeneralOpenAIRequest{
		Model:       claudeRequest.Model,
		Temperature: claudeRequest.Temperature,
	}
	if claudeRequest.MaxTokens != nil {
		openAIRequest.MaxTokens = kitutil.GetPointer(*claudeRequest.MaxTokens)
	}
	if claudeRequest.TopP != nil {
		openAIRequest.TopP = kitutil.GetPointer(*claudeRequest.TopP)
	}
	if claudeRequest.TopK != nil {
		openAIRequest.TopK = kitutil.GetPointer(*claudeRequest.TopK)
	}
	if claudeRequest.Stream != nil {
		openAIRequest.Stream = kitutil.GetPointer(*claudeRequest.Stream)
	}
	reasoningIntent, effectiveEffort, err := claudeRequestReasoningIntent(&claudeRequest, info)
	if err != nil {
		return nil, reasoning.AsClientError(err)
	}

	isOpenRouter := convmeta.OptionsOf(info).OpenRouterDialect
	if isOpenRouter {
		if effort := claudeRequest.GetEfforts(); effort != "" {
			effortBytes, _ := kitutil.Marshal(effort)
			openAIRequest.Verbosity = effortBytes
		}
		if !reasoningIntent.IsEmpty() {
			var reasoningConfig openRouterRequestReasoning
			disabled := reasoningIntent.Mode == reasoning.ModeDisabled || reasoningIntent.Effort == reasoning.EffortNone
			enabled := !disabled
			reasoningConfig.Enabled = &enabled
			if enabled && reasoningIntent.BudgetTokens != nil && reasoningIntent.Mode != reasoning.ModeAdaptive {
				reasoningConfig = openRouterRequestReasoning{
					Enabled:   &enabled,
					MaxTokens: *reasoningIntent.BudgetTokens,
				}
			} else if enabled {
				reasoningConfig.Effort = string(reasoning.EffectiveEffort(reasoningIntent))
			}
			if reasoningIntent.IncludeThoughts != nil {
				reasoningConfig.Exclude = !*reasoningIntent.IncludeThoughts
			}
			reasoningJSON, err := kitutil.Marshal(reasoningConfig)
			if err != nil {
				return nil, fmt.Errorf("failed to marshal reasoning: %w", err)
			}
			openAIRequest.Reasoning = reasoningJSON
		}
	} else {
		if err := reasoning.ApplyToOpenAIChat(&openAIRequest, reasoningIntent); err != nil {
			return nil, reasoning.AsClientError(err)
		}
		if info != nil {
			// Keep the outgoing -thinking suffix so a cascaded downstream
			// new-api can recover reasoning intent from the model name. This
			// is an emission-side policy, not converter-side suffix parsing.
			thinkingSuffix := "-thinking"
			if strings.HasSuffix(info.GetOriginModelName(), thinkingSuffix) &&
				!strings.HasSuffix(openAIRequest.Model, thinkingSuffix) {
				openAIRequest.Model = openAIRequest.Model + thinkingSuffix
			}
		}
	}
	if info != nil && effectiveEffort != "" {
		info.SetReasoningEffort(string(effectiveEffort))
	}

	if len(claudeRequest.StopSequences) > 0 {
		openAIRequest.Stop = claudeRequest.StopSequences
	}

	tools, _ := kitutil.Any2Type[[]dto.Tool](claudeRequest.Tools)
	openAITools := make([]dto.ToolCallRequest, 0)
	for _, claudeTool := range tools {
		openAITool := dto.ToolCallRequest{
			Type: "function",
			Function: dto.FunctionRequest{
				Name:        claudeTool.Name,
				Description: claudeTool.Description,
				Parameters:  claudeTool.InputSchema,
			},
		}
		openAITools = append(openAITools, openAITool)
	}
	openAIRequest.Tools = openAITools

	breakpoints := openAIBreakpoints(info, types.RelayFormatOpenAI)
	openAIMessages := make([]dto.Message, 0)
	if claudeRequest.System != nil {
		if claudeRequest.IsStringSystem() && claudeRequest.GetStringSystem() != "" {
			openAIMessage := dto.Message{
				Role: "system",
			}
			openAIMessage.SetStringContent(claudeRequest.GetStringSystem())
			openAIMessages = append(openAIMessages, openAIMessage)
		} else {
			systems := claudeRequest.ParseSystem()
			if len(systems) > 0 {
				openAIMessage := dto.Message{
					Role: "system",
				}
				if isOpenRouter && (strings.HasPrefix(convmeta.UpstreamModelName(info), "anthropic/claude") ||
					slices.ContainsFunc(systems, func(part dto.ClaudeMediaMessage) bool {
						return len(part.CacheControl) > 0
					})) {
					systemMediaMessages := make([]dto.MediaContent, 0, len(systems))
					for _, system := range systems {
						message := dto.MediaContent{
							Type:         "text",
							Text:         system.GetText(),
							CacheControl: system.CacheControl,
						}
						systemMediaMessages = append(systemMediaMessages, message)
					}
					openAIMessage.SetMediaContent(systemMediaMessages)
				} else if breakpoints.markedSystem(systems) {
					parts := make([]dto.MediaContent, 0, len(systems))
					for _, system := range systems {
						parts = append(parts, dto.MediaContent{Type: "text", Text: system.GetText(), PromptCacheBreakpoint: breakpoints.marker(system)})
					}
					openAIMessage.SetMediaContent(parts)
				} else {
					var systemStr strings.Builder
					for _, system := range systems {
						if system.Text != nil {
							systemStr.WriteString(*system.Text)
						}
					}
					openAIMessage.SetStringContent(systemStr.String())
				}
				openAIMessages = append(openAIMessages, openAIMessage)
			}
		}
	}

	for messageIndex, claudeMessage := range claudeRequest.Messages {
		openAIMessage := dto.Message{
			Role: claudeMessage.Role,
		}
		if claudeMessage.IsStringContent() {
			openAIMessage.SetStringContent(claudeMessage.GetStringContent())
		} else {
			content, err := claudeMessage.ParseContent()
			if err != nil {
				return nil, err
			}
			var toolCalls []dto.ToolCallRequest
			mediaMessages := make([]dto.MediaContent, 0, len(content))

			// 并行工具必须连续发送，带边界的工具图片延后到本批工具之后。
			lastResult := -1
			hasBoundary := false
			if breakpoints != noBreakpoints {
				for i, block := range content {
					if block.Type == "tool_result" {
						lastResult = i
						hasBoundary = hasBoundary || len(breakpoints.marker(block)) > 0
					}
				}
			}
			for blockIndex, mediaMsg := range content {
				switch mediaMsg.Type {
				case "text", "input_text":
					message := dto.MediaContent{Type: "text", Text: mediaMsg.GetText()}
					if isOpenRouter {
						message.CacheControl = mediaMsg.CacheControl
					}
					message.PromptCacheBreakpoint = breakpoints.marker(mediaMsg)
					mediaMessages = append(mediaMessages, message)
				case "image":
					url := claudeSourceURL(mediaMsg.Source)
					if url == "" {
						continue
					}
					mediaMessage := dto.MediaContent{Type: "image_url", ImageUrl: &dto.MessageImageUrl{Url: url}, PromptCacheBreakpoint: breakpoints.marker(mediaMsg)}
					mediaMessages = append(mediaMessages, mediaMessage)
				case "tool_use":
					toolCall := dto.ToolCallRequest{
						ID:   mediaMsg.Id,
						Type: "function",
						Function: dto.FunctionRequest{
							Name:      mediaMsg.Name,
							Arguments: requestToJSONString(mediaMsg.Input),
						},
					}
					toolCalls = append(toolCalls, toolCall)
				case "tool_result":
					toolName := mediaMsg.Name
					if toolName == "" {
						toolName = claudeRequest.SearchToolNameByToolCallId(mediaMsg.ToolUseId)
					}
					oaiToolMessage := dto.Message{
						Role:       "tool",
						Name:       &toolName,
						ToolCallId: mediaMsg.ToolUseId,
					}
					text, images := claudeToolResultForChat(mediaMsg, hasBoundary)
					oaiToolMessage.SetStringContent(text)
					mediaMessages = append(mediaMessages, images...)
					if marker := breakpoints.marker(mediaMsg); len(marker) > 0 {
						switch {
						case len(mediaMessages) > 0 && blockIndex != lastResult:
							loss := types.ConversionDiagnostic{
								From: types.RelayFormatClaude, To: types.RelayFormatOpenAI,
								Code:     "cache_breakpoint_reordered",
								Path:     fmt.Sprintf("messages[%d].content[%d].cache_control", messageIndex, blockIndex),
								Message:  "The cache boundary would split a Chat tool batch, so it was omitted",
								Severity: types.ConversionDiagnosticWarning,
							}
							if err := types.RejectConversionLoss(convmeta.OptionsOf(info).EffectiveToolLossPolicy(), []types.ConversionDiagnostic{loss}); err != nil {
								return nil, err
							}
							convdiag.Add(ctx, loss)
						case len(mediaMessages) > 0:
							mediaMessages[len(mediaMessages)-1].PromptCacheBreakpoint = marker
						case oaiToolMessage.StringContent() != "":
							oaiToolMessage.SetMediaContent([]dto.MediaContent{{Type: "text", Text: oaiToolMessage.StringContent(), PromptCacheBreakpoint: marker}})
						}
					}
					openAIMessages = append(openAIMessages, oaiToolMessage)
				}
			}

			if len(toolCalls) > 0 {
				openAIMessage.SetToolCalls(toolCalls)
			}
			if len(mediaMessages) > 0 && len(toolCalls) == 0 {
				openAIMessage.SetMediaContent(mediaMessages)
			}
		}
		if len(openAIMessage.ParseContent()) > 0 || len(openAIMessage.ToolCalls) > 0 {
			openAIMessages = append(openAIMessages, openAIMessage)
		}
	}

	openAIRequest.Messages = openAIMessages
	return &openAIRequest, nil
}

func requestToJSONString(v any) string {
	b, err := kitutil.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Chat 工具消息不能放图片。存在缓存边界时，将图片附到紧随工具批次的用户消息。
func claudeToolResultForChat(result dto.ClaudeMediaMessage, hasBoundary bool) (string, []dto.MediaContent) {
	if result.IsStringContent() {
		return result.GetStringContent(), nil
	}
	parts := result.ParseMediaContent()
	if hasBoundary && len(parts) > 0 {
		var text strings.Builder
		var images []dto.MediaContent
		for _, part := range parts {
			if part.Type == "text" {
				text.WriteString(part.GetText())
				continue
			}
			url := claudeSourceURL(part.Source)
			if part.Type != "image" || url == "" {
				images = nil
				break
			}
			images = append(images, dto.MediaContent{Type: dto.ContentTypeImageURL, ImageUrl: &dto.MessageImageUrl{Url: url}})
		}
		if len(images) > 0 {
			return text.String(), images
		}
	}
	encoded, _ := kitutil.Marshal(parts)
	return string(encoded), nil
}
