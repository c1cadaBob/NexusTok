package toolconv

import (
	"testing"

	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/convmeta"
	kitutil "github.com/c1cadaBob/NexusTok/relaykit/relayconvert/kitutil"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func geminiCodeExecutionRequest(t *testing.T) *dto.GeminiChatRequest {
	t.Helper()
	tools, err := kitutil.Marshal([]map[string]any{{"codeExecution": map[string]any{}}})
	require.NoError(t, err)
	return &dto.GeminiChatRequest{
		Contents: []dto.GeminiChatContent{
			{Role: "user", Parts: []dto.GeminiPart{{Text: "run this"}}},
		},
		Tools: tools,
	}
}

func hasDiagnosticCode(diagnostics []types.ConversionDiagnostic, code string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == code {
			return true
		}
	}
	return false
}

func TestDefaultPolicyAllowsGeminiCodeExecutionToOpenAI(t *testing.T) {
	t.Parallel()

	_, set, err := ExtractRequest(types.RelayFormatGemini, types.RelayFormatOpenAI, geminiCodeExecutionRequest(t))
	require.NoError(t, err)
	target := &dto.GeneralOpenAIRequest{
		Model:    "gpt-4o",
		Messages: []dto.Message{{Role: "user", Content: "run this"}},
	}

	out, diagnostics, err := AttachRequest(types.RelayFormatOpenAI, target, set, &convmeta.Options{})
	require.NoError(t, err)
	require.NotNil(t, out)
	assert.True(t, hasDiagnosticCode(diagnostics, "unsupported_hosted_tool"))
	assert.Equal(t, types.ConversionLossPolicyAllow, (&convmeta.Options{}).EffectiveToolLossPolicy())
}

func TestResponsePhaseNeverRejectsEvenUnderStrictPolicy(t *testing.T) {
	t.Parallel()

	text := "hello"
	resp := &dto.ClaudeResponse{
		Type:       "message",
		Role:       "assistant",
		StopReason: "pause_turn",
		Content: []dto.ClaudeMediaMessage{
			{Type: "redacted_thinking", Data: "secret"},
			{Type: "text", Text: &text},
		},
	}
	diagnostics := InspectResponse(types.RelayFormatClaude, types.RelayFormatOpenAI, resp)
	require.True(t, hasDiagnosticCode(diagnostics, "continuation_state_lost"))
	require.Error(t, types.RejectConversionLoss(types.ConversionLossPolicyStrict, diagnostics))

	_, hosted, err := ExtractHostedResponse(types.RelayFormatClaude, resp)
	require.NoError(t, err)
	out, _, err := AttachHostedResponse(
		types.RelayFormatOpenAI,
		&dto.OpenAITextResponse{},
		hosted,
		&convmeta.Options{ToolLossPolicy: types.ConversionLossPolicyStrict},
	)
	require.NoError(t, err)
	require.NotNil(t, out)
}

func TestSafePolicyRejectsRequestPhaseHostedToolLoss(t *testing.T) {
	t.Parallel()

	_, set, err := ExtractRequest(types.RelayFormatGemini, types.RelayFormatOpenAI, geminiCodeExecutionRequest(t))
	require.NoError(t, err)
	target := &dto.GeneralOpenAIRequest{
		Model:    "gpt-4o",
		Messages: []dto.Message{{Role: "user", Content: "run this"}},
	}

	_, diagnostics, err := AttachRequest(
		types.RelayFormatOpenAI,
		target,
		set,
		&convmeta.Options{ToolLossPolicy: types.ConversionLossPolicySafe},
	)
	require.Error(t, err)
	var loss *types.ConversionLossError
	require.ErrorAs(t, err, &loss)
	require.NotEmpty(t, loss.Diagnostics)
	assert.True(t, hasDiagnosticCode(loss.Diagnostics, "unsupported_hosted_tool"))
	assert.True(t, hasDiagnosticCode(diagnostics, "unsupported_hosted_tool"))
}

func TestClaudeToolTopLevelSchema(t *testing.T) {
	var source dto.OpenAIResponsesRequest
	const tools = `[{"type":"function","name":"edit","parameters":{"additionalProperties":false,"required":["id"],
 "oneOf":[{"properties":{"x":{"type":"string"}},"required":["x","a"]},{"properties":{"x":{"type":"number"}},"required":["x","b"]}],
 "anyOf":[{"required":["y"]},{"required":["z"]}],
 "allOf":[{"properties":{"addr":{"oneOf":[{"type":"string"},{"type":"number"}]}},"required":["c"]},{"required":["d"]}]}}]`
	source.Tools = []byte(tools)
	_, set, err := ExtractRequest(types.RelayFormatOpenAIResponses, types.RelayFormatClaude, &source)
	require.NoError(t, err)
	out, diagnostics, err := AttachRequest(types.RelayFormatClaude, &dto.ClaudeRequest{}, set, nil)
	require.NoError(t, err)
	assert.True(t, hasDiagnosticCode(diagnostics, "claude_top_level_schema_union_flattened"))
	data, err := kitutil.Marshal(out.(*dto.ClaudeRequest).Tools)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"name":"edit","input_schema":{"type":"object","additionalProperties":false,"required":["id","x","c","d"],"properties":{"x":{"anyOf":[{"type":"string"},{"type":"number"}]},"addr":{"oneOf":[{"type":"string"},{"type":"number"}]}}}}]`, string(data))
	assert.JSONEq(t, tools, string(source.Tools))
}
