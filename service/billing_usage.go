package service

import (
	"cmp"

	"github.com/c1cadaBob/NexusTok/model"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/gin-gonic/gin"
)

const (
	usageBillingPathLocal              = "local"
	usageBillingPathUpstream           = "upstream"
	usageBillingPathOpenAI             = "billing-usage-openai"
	usageBillingPathOpenAIEstimated    = "billing-usage-openai-estimated"
	usageBillingPathAnthropic          = "billing-usage-anthropic"
	usageBillingPathAnthropicEstimated = "billing-usage-anthropic-estimated"
	usageBillingPathGemini             = "billing-usage-gemini"
	usageBillingPathGeminiEstimated    = "billing-usage-gemini-estimated"
)

func effectiveBillingUsage(usage *dto.Usage) *dto.Usage {
	if billingUsage, ok := usageFromBillingUsage(usage); ok {
		return billingUsage
	}
	return usage
}

func usageBillingPathForLog(isLocalCountTokens bool, usage *dto.Usage) string {
	effectiveUsage, ok := usageFromBillingUsage(usage)
	if !ok {
		if isLocalCountTokens {
			return usageBillingPathLocal
		}
		return usageBillingPathUpstream
	}

	switch effectiveUsage.UsageSemantic {
	case dto.BillingUsageSemanticOpenAI:
		if usage.BillingUsage.Estimated {
			return usageBillingPathOpenAIEstimated
		}
		return usageBillingPathOpenAI
	case dto.BillingUsageSemanticAnthropic:
		if usage.BillingUsage.Estimated {
			return usageBillingPathAnthropicEstimated
		}
		return usageBillingPathAnthropic
	case dto.BillingUsageSemanticGemini:
		if usage.BillingUsage.Estimated {
			return usageBillingPathGeminiEstimated
		}
		return usageBillingPathGemini
	}

	return usageBillingPathUpstream
}

func appendUsageBillingPathForLog(other *model.LogOther, isLocalCountTokens bool, usage *dto.Usage) {
	if other == nil {
		return
	}
	other.SetAdmin("usage_billing_path", usageBillingPathForLog(isLocalCountTokens, usage))
}

func usageFromBillingUsage(usage *dto.Usage) (*dto.Usage, bool) {
	if usage == nil || usage.BillingUsage == nil {
		return nil, false
	}
	return usage.BillingUsage.CanonicalUsage()
}

// 跨网关计费快照内外都缺少输出量时，仅为计费补估实际正文，不改动下发的 usage。
func EstimateForwardedOutput(info *relaycommon.RelayInfo, text func() string) {
	u := info.Generation.Usage
	if u == nil || u.BillingUsage == nil || u.CompletionTokens != 0 || u.OutputTokens != 0 {
		return
	}
	native, ok := u.BillingUsage.CanonicalUsage()
	if !ok || native.CompletionTokens != 0 {
		return
	}
	if content := text(); content != "" {
		u.CompletionTokens = CountTextToken(content, info.GetUpstreamModelName())
		u.TotalTokens = max(u.TotalTokens, u.PromptTokens+u.CompletionTokens)
	}
}

// GenerationUsage 合并转换前的累计快照。转换器可能只看到末帧，不能用其生成的快照覆盖上游原始计数。
func GenerationUsage(info *relaycommon.RelayInfo, fallback *dto.Usage) *dto.Usage {
	g := &info.Generation
	if g.Usage == nil {
		return fallback
	}
	usage := dto.MergeUsageNonZero(nil, fallback)
	usage.BillingUsage = nil
	dto.MergeUsageNonZero(usage, g.Usage)
	if g.CacheReadCleared {
		usage.PromptTokensDetails.CachedTokens = 0
		usage.PromptCacheHitTokens = 0
		if usage.InputTokensDetails != nil {
			usage.InputTokensDetails.CachedTokens = 0
		}
	}
	// 仅补齐同一 OpenAI 口径的缺项，不覆盖嵌套快照明确上报的零或混用不同输入基数的缓存。
	if b := usage.BillingUsage; b != nil && dto.HasOpenAIUsageTokens(b.OpenAIUsage) &&
		(usage.UsageSemantic == "" || usage.UsageSemantic == dto.BillingUsageSemanticOpenAI) {
		native := b.OpenAIUsage
		if !g.NativeInputReported && native.PromptTokens == 0 && native.InputTokens == 0 {
			native.PromptTokens = g.Usage.PromptTokens
		}
		if cached := g.Usage.PromptTokensDetails.CachedTokens; !g.NativeCacheReported && cached > 0 &&
			cached <= g.Usage.PromptTokens && cmp.Or(native.PromptTokens, native.InputTokens) == g.Usage.PromptTokens &&
			native.PromptTokensDetails.CachedTokens == 0 && native.PromptCacheHitTokens == 0 &&
			(native.InputTokensDetails == nil || native.InputTokensDetails.CachedTokens == 0) {
			native.PromptTokensDetails.CachedTokens = cached
		}
	}
	if native, ok := usageFromBillingUsage(usage); ok && native.CompletionTokens == 0 && usage.CompletionTokens > 0 {
		usage.BillingUsage = dto.CloneBillingUsageWithEstimatedCompletion(usage.BillingUsage, usage.CompletionTokens)
	}
	return usage
}

func hasOutputTokens(u *dto.Usage) bool {
	if u == nil {
		return false
	}
	d := u.CompletionTokenDetails
	return u.CompletionTokens > 0 || u.OutputTokens > 0 || d.TextTokens > 0 || d.ReasoningTokens > 0 || d.AudioTokens > 0 || d.ImageTokens > 0
}

func hasExecutedTool(c *gin.Context, info *relaycommon.RelayInfo) bool {
	if c.GetInt("claude_web_search_requests") > 0 || c.GetBool("gemini_google_search_call") {
		return true
	}
	if info.ResponsesUsageInfo != nil {
		for _, tool := range info.BuiltInTools {
			if tool != nil && tool.CallCount > 0 {
				return true
			}
		}
	}
	return false
}

// 传输或协议错误仍走原退款路径，只有上游实际报告的用量或已执行工具可以触发失败结算。
func HasFailedGenerationUsage(c *gin.Context, info *relaycommon.RelayInfo) bool {
	if !info.IsGenerationRequest() || !info.Generation.Unfinished || info.Generation.Rejected {
		return false
	}
	u := effectiveBillingUsage(info.Generation.Usage)
	return hasExecutedTool(c, info) || u != nil && (u.PromptTokens > 0 || u.InputTokens > 0 ||
		u.PromptTokensDetails.CachedTokens > 0 || u.PromptTokensDetails.CachedCreationTokens > 0 || hasOutputTokens(u))
}

func IsEmptyGenerationFailure(c *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage) bool {
	if status := info.StreamStatus; status != nil && (status.EndReason == relaycommon.StreamEndReasonClientGone || status.EndReason == relaycommon.StreamEndReasonPingFail) {
		return false
	}
	if !info.IsGenerationRequest() || !info.Generation.Unfinished || info.Generation.Rejected ||
		info.Generation.HasOutput || info.StreamOutputDelivered || hasExecutedTool(c, info) ||
		c.GetBool("stream_write_failed") || c.Request != nil && c.Request.Context().Err() != nil {
		return false
	}
	return !hasOutputTokens(usage) && !hasOutputTokens(effectiveBillingUsage(usage))
}
