package claudemessages

import (
	"encoding/json"
	"slices"

	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/convmeta"
	sharedclaude "github.com/c1cadaBob/NexusTok/relaykit/relayconvert/internal/shared/claude"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
)

type breakpointTarget uint8

const (
	noBreakpoints breakpointTarget = iota
	textBreakpoints
	nativeBreakpoints
)

func openAIBreakpoints(info convmeta.Meta, target types.RelayFormat) breakpointTarget {
	opts := convmeta.OptionsOf(info)
	if opts.OpenRouterDialect && target == types.RelayFormatOpenAIResponses {
		return textBreakpoints
	}
	if opts.NativeOpenAI && dto.GetOpenAIChatCapabilities(convmeta.UpstreamModelName(info), "").SupportsPromptCacheBreakpoints {
		return nativeBreakpoints
	}
	return noBreakpoints
}

// 只映射显式边界，不把 5 分钟或 1 小时提升成 30 分钟或 12 小时。
func (target breakpointTarget) marker(block dto.ClaudeMediaMessage) json.RawMessage {
	if target == noBreakpoints || len(block.CacheControl) == 0 {
		return nil
	}
	switch block.Type {
	case "image", "document":
		if target != nativeBreakpoints {
			return nil
		}
	case "text", "input_text", "":
		if block.GetText() == "" {
			return nil
		}
	case "tool_result":
	default:
		return nil
	}
	if sharedclaude.CacheControl(block.CacheControl, nil) == nil {
		return nil
	}
	return json.RawMessage(`{"mode":"explicit"}`)
}

func (target breakpointTarget) markedSystem(system []dto.ClaudeMediaMessage) bool {
	return target != noBreakpoints && slices.ContainsFunc(system, func(block dto.ClaudeMediaMessage) bool { return len(target.marker(block)) > 0 })
}
