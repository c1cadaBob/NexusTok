package relay

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	openaichannel "github.com/c1cadaBob/NexusTok/relay/channel/openai"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	relayconstant "github.com/c1cadaBob/NexusTok/relay/constant"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert"
	relaytypes "github.com/c1cadaBob/NexusTok/relaykit/types"
	hosttypes "github.com/c1cadaBob/NexusTok/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestIsResponsesEventStreamContentType(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		want        bool
	}{
		{name: "plain", contentType: "text/event-stream", want: true},
		{name: "mixed case with charset", contentType: "Text/Event-Stream; charset=utf-8", want: true},
		{name: "json", contentType: "application/json", want: false},
		{name: "empty", contentType: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isResponsesEventStreamContentType(tt.contentType))
		})
	}
}

func TestRecalcQuotaFromRatiosIgnoresInvalidMultipliers(t *testing.T) {
	info := &relaycommon.RelayInfo{
		PriceData: hosttypes.PriceData{
			Quota: 100,
		},
	}
	info.PriceData.AddOtherRatio("duration", 2)

	quota, ok := recalcQuotaFromRatios(info, map[string]float64{
		"duration": 3,
		"zero":     0,
		"negative": -1,
		"nan":      math.NaN(),
		"inf":      math.Inf(1),
	})

	require.True(t, ok)
	assert.Equal(t, 150, quota)
	assert.True(t, info.PriceData.HasOtherRatio("duration"))
}

func TestRecalcQuotaFromRatiosRejectsAllInvalidAdjustedRatios(t *testing.T) {
	info := &relaycommon.RelayInfo{
		PriceData: hosttypes.PriceData{
			Quota: 100,
		},
	}
	info.PriceData.AddOtherRatio("duration", 2)

	quota, ok := recalcQuotaFromRatios(info, map[string]float64{
		"zero":     0,
		"negative": -1,
		"nan":      math.NaN(),
		"inf":      math.Inf(1),
	})

	require.False(t, ok)
	assert.Equal(t, 0, quota)
	assert.True(t, info.PriceData.HasOtherRatio("duration"))
}

func TestTextRequestViaResponsesConvertsClaudeDirectly(t *testing.T) {
	type capturedRequest struct {
		path string
		body []byte
	}
	captured := make(chan capturedRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		captured <- capturedRequest{path: r.URL.Path, body: body}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"resp_1",
			"object":"response",
			"status":"completed",
			"model":"gpt-5.6-sol",
			"output":[{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],
			"usage":{"input_tokens":3,"output_tokens":2,"total_tokens":5}
		}`))
	}))
	defer server.Close()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	c.Request.Header.Set("Content-Type", "application/json")

	info := &relaycommon.RelayInfo{
		RelayMode:              relayconstant.RelayModeChatCompletions,
		RelayFormat:            relaytypes.RelayFormatClaude,
		OriginModelName:        "gpt-5.6-sol",
		RequestConversionChain: []relaytypes.RelayFormat{relaytypes.RelayFormatClaude},
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			ChannelBaseUrl:    server.URL,
			ApiKey:            "test-key",
			UpstreamModelName: "gpt-5.6-sol",
		},
	}
	adaptor := &openaichannel.Adaptor{}
	adaptor.Init(info)
	request := &dto.ClaudeRequest{
		Model:    "gpt-5.6-sol",
		Thinking: &dto.Thinking{Type: "adaptive", Display: "summarized"},
		Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}},
	}

	usage, apiErr := textRequestViaResponses(c, info, adaptor, request)

	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 5, usage.TotalTokens)
	assert.Equal(t, []relaytypes.RelayFormat{relaytypes.RelayFormatClaude, relaytypes.RelayFormatOpenAIResponses}, info.RequestConversionChain)

	upstream := <-captured
	assert.Equal(t, "/v1/responses", upstream.path)
	var upstreamBody map[string]any
	require.NoError(t, common.Unmarshal(upstream.body, &upstreamBody))
	assert.NotContains(t, upstreamBody, "messages")
	reasoning, ok := upstreamBody["reasoning"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "high", reasoning["effort"])
	assert.Equal(t, "detailed", reasoning["summary"])

	var response dto.ClaudeResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Content, 1)
	assert.Equal(t, "ok", response.Content[0].GetText())
}

func TestTextRequestViaResponsesPreservesFlatCustomTool(t *testing.T) {
	const flatTool = `{"type":"custom","name":"ApplyPatch","description":"Apply a patch","format":{"type":"grammar","syntax":"lark","definition":"start: \"x\""}}`
	const flatChoice = `{"type":"custom","name":"ApplyPatch"}`

	type capturedRequest struct {
		path string
		body []byte
	}
	captured := make(chan capturedRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		captured <- capturedRequest{path: r.URL.Path, body: body}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"resp_1",
			"object":"response",
			"status":"completed",
			"model":"gpt-test",
			"output":[{"type":"custom_tool_call","id":"ct_1","call_id":"call_1","name":"ApplyPatch","input":"*** Begin Patch\n*** End Patch"}],
			"usage":{"input_tokens":3,"output_tokens":2,"total_tokens":5}
		}`))
	}))
	defer server.Close()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("Content-Type", "application/json")

	rawBody := []byte(`{"model":"gpt-test","messages":[{"role":"user","content":"edit"}],"tools":[` + flatTool + `],"tool_choice":` + flatChoice + `}`)
	var ingressReq dto.GeneralOpenAIRequest
	require.NoError(t, common.Unmarshal(rawBody, &ingressReq))
	request, err := common.DeepCopy(&ingressReq)
	require.NoError(t, err)

	info := &relaycommon.RelayInfo{
		RelayMode:              relayconstant.RelayModeChatCompletions,
		RelayFormat:            relaytypes.RelayFormatOpenAI,
		OriginModelName:        "gpt-test",
		RequestConversionChain: []relaytypes.RelayFormat{relaytypes.RelayFormatOpenAI},
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			ChannelBaseUrl:    server.URL,
			ApiKey:            "test-key",
			UpstreamModelName: "gpt-test",
		},
	}
	adaptor := &openaichannel.Adaptor{}
	adaptor.Init(info)

	usage, apiErr := textRequestViaResponses(c, info, adaptor, request)

	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 5, usage.TotalTokens)

	upstream := <-captured
	assert.Equal(t, "/v1/responses", upstream.path)
	var upstreamReq dto.OpenAIResponsesRequest
	require.NoError(t, common.Unmarshal(upstream.body, &upstreamReq))
	assert.JSONEq(t, "["+flatTool+"]", string(upstreamReq.Tools))
	assert.JSONEq(t, flatChoice, string(upstreamReq.ToolChoice))

	var response dto.OpenAITextResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Choices, 1)
	toolCalls := response.Choices[0].Message.ParseToolCalls()
	require.Len(t, toolCalls, 1)
	assert.Equal(t, dto.CustomType, toolCalls[0].Type)
	assert.JSONEq(t, `{"name":"ApplyPatch","input":"*** Begin Patch\n*** End Patch"}`, string(toolCalls[0].Custom))
}

func TestApplySystemPromptIfNeededSkipsToolLoadingMessages(t *testing.T) {
	tools := json.RawMessage(`[{"type":"function","function":{"name":"get_current_time","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}]`)
	toolLoading := dto.Message{Role: "system", Tools: tools}
	user := dto.Message{Role: "user", Content: "What time is it in Beijing?"}

	tests := []struct {
		name         string
		messages     []dto.Message
		wantMessages []dto.Message
		wantOverride bool
	}{
		{
			name:     "tool loading message alone is not a system prompt",
			messages: []dto.Message{toolLoading, user},
			wantMessages: []dto.Message{
				{Role: "system", Content: "Answer in English."},
				toolLoading,
				user,
			},
		},
		{
			name:     "override targets the real system prompt only",
			messages: []dto.Message{toolLoading, {Role: "system", Content: "You are Kimi."}, user},
			wantMessages: []dto.Message{
				toolLoading,
				{Role: "system", Content: "Answer in English.\nYou are Kimi."},
				user,
			},
			wantOverride: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelSetting: dto.ChannelSettings{
						SystemPrompt:         "Answer in English.",
						SystemPromptOverride: true,
					},
				},
			}
			request := &dto.GeneralOpenAIRequest{
				Model:    "kimi-k3",
				Messages: append([]dto.Message(nil), tt.messages...),
			}

			applySystemPromptIfNeeded(c, info, request)

			require.Len(t, request.Messages, len(tt.wantMessages))
			for i, want := range tt.wantMessages {
				got := request.Messages[i]
				assert.Equal(t, want.Role, got.Role, "message %d role", i)
				assert.Equal(t, want.Content, got.Content, "message %d content", i)
				if len(want.Tools) > 0 {
					assert.JSONEq(t, string(want.Tools), string(got.Tools), "message %d tools", i)
				} else {
					assert.Empty(t, got.Tools, "message %d tools", i)
				}
			}
			_, overrideSet := common.GetContextKey(c, constant.ContextKeySystemPromptOverride)
			assert.Equal(t, tt.wantOverride, overrideSet)
		})
	}
}

func TestClaudeExplicitBreakpointsByUpstream(t *testing.T) {
	const raw = `{
	"model":"alias","system":[{"type":"text","text":"prefix","cache_control":{"type":"ephemeral","ttl":"1h"}},{"type":"text","text":"suffix"}],
	"messages":[{"role":"user","content":[{"type":"text","text":"reference","cache_control":{"type":"ephemeral"}},{"type":"text","text":"question"}]},
	{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"read","input":{}}]},
	{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"result","cache_control":{"type":"ephemeral"}}]}]}`
	native := constant.GetChannelBaseURL(constant.ChannelTypeOpenAI)
	for _, tc := range []struct {
		name       string
		channel    int
		url, model string
		target     relaytypes.RelayFormat
		want       bool
	}{
		{"chat", constant.ChannelTypeOpenAI, native, "gpt-5.6-sol", relaytypes.RelayFormatOpenAI, true},
		{"responses", constant.ChannelTypeOpenAI, native + "/", "gpt-6.2-astra", relaytypes.RelayFormatOpenAIResponses, true},
		{"snapshot", constant.ChannelTypeOpenAI, native, "gpt-5.6-2026-07-01", relaytypes.RelayFormatOpenAIResponses, true},
		{"OpenRouter Responses", constant.ChannelTypeOpenRouter, "https://openrouter.ai/api", "anthropic/claude-sonnet-4", relaytypes.RelayFormatOpenAIResponses, true},
		{"old model", constant.ChannelTypeOpenAI, native, "gpt-5.5", relaytypes.RelayFormatOpenAI, false},
		{"unknown compat", constant.ChannelTypeOpenAI, "https://other.example", "gpt-5.6", relaytypes.RelayFormatOpenAIResponses, false},
		{"strict", constant.ChannelTypeAzure, "https://other.example", "glm-5.2", relaytypes.RelayFormatOpenAI, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req dto.ClaudeRequest
			require.NoError(t, common.Unmarshal([]byte(raw), &req))
			info := &relaycommon.RelayInfo{OriginModelName: "alias", ChannelMeta: &relaycommon.ChannelMeta{ChannelType: tc.channel, ChannelBaseUrl: tc.url, UpstreamModelName: tc.model}}
			result, err := relayconvert.ConvertRequest(t.Context(), info, tc.target, &req)
			require.NoError(t, err)
			wire, err := common.Marshal(result.Value)
			require.NoError(t, err)
			assert.NotContains(t, string(wire), "cache_control")
			assert.NotContains(t, string(wire), "prompt_cache_options")
			if !tc.want {
				assert.NotContains(t, string(wire), "prompt_cache_breakpoint")
				return
			}
			paths := []string{"messages.0.content.0", "messages.1.content.0", "messages.3.content.0"}
			if tc.target == relaytypes.RelayFormatOpenAIResponses {
				paths = []string{"input.0.content.0", "input.1.content.0", "input.3.output.0"}
				assert.Equal(t, "developer", gjson.GetBytes(wire, "input.0.role").String())
				assert.False(t, gjson.GetBytes(wire, "instructions").Exists())
			}
			assert.Equal(t, len(paths), strings.Count(string(wire), `"prompt_cache_breakpoint"`))
			for _, path := range paths {
				assert.JSONEq(t, `{"mode":"explicit"}`, gjson.GetBytes(wire, path+".prompt_cache_breakpoint").Raw, path)
			}
		})
	}
}

func TestClaudeToolResultBreakpointFollowsImages(t *testing.T) {
	const image = `{"type":"image","source":{"type":"url","url":"https://example.test/i.png"}}`
	const mark = `,"cache_control":{"type":"ephemeral"}`
	for _, tc := range []struct{ name, results, path string }{
		{"image only", `{"type":"tool_result","tool_use_id":"a","content":[` + image + `]` + mark + `}`, "messages.1.content.0"},
		{"text and image", `{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"seen"},` + image + `]` + mark + `}`, "messages.1.content.0"},
		{"earlier parallel image", `{"type":"tool_result","tool_use_id":"a","content":[` + image + `]},{"type":"tool_result","tool_use_id":"b","content":"ok"` + mark + `}`, "messages.2.content.0"},
		{"later parallel result", `{"type":"tool_result","tool_use_id":"a","content":[` + image + `]` + mark + `},{"type":"tool_result","tool_use_id":"b","content":"ok"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req dto.ClaudeRequest
			require.NoError(t, common.Unmarshal([]byte(`{"model":"gpt-5.6","messages":[{"role":"user","content":[`+tc.results+`,{"type":"text","text":"next"}]}]}`), &req))
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, ChannelBaseUrl: constant.GetChannelBaseURL(constant.ChannelTypeOpenAI), UpstreamModelName: req.Model}}
			out, err := relayconvert.ConvertRequest(t.Context(), info, relaytypes.RelayFormatOpenAI, &req)
			require.NoError(t, err)
			wire, err := common.Marshal(out.Value)
			require.NoError(t, err)
			assert.Contains(t, string(wire), "https://example.test/i.png")
			if tc.path == "" {
				assert.NotContains(t, string(wire), "prompt_cache_breakpoint")
				require.Len(t, out.Diagnostics, 1)
				assert.Equal(t, "cache_breakpoint_reordered", out.Diagnostics[0].Code)
				strict := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType: constant.ChannelTypeOpenAI, ChannelBaseUrl: info.ChannelBaseUrl, UpstreamModelName: req.Model,
					ChannelOtherSettings: dto.ChannelOtherSettings{ToolLossPolicy: "strict"},
				}}
				_, err = relayconvert.ConvertRequest(t.Context(), strict, relaytypes.RelayFormatOpenAI, &req)
				var loss *relaytypes.ConversionLossError
				require.ErrorAs(t, err, &loss)
				assert.Equal(t, out.Diagnostics, loss.Diagnostics)
				return
			}
			assert.Equal(t, 1, strings.Count(string(wire), "prompt_cache_breakpoint"))
			assert.Equal(t, "image_url", gjson.GetBytes(wire, tc.path+".type").String())
			assert.Equal(t, "explicit", gjson.GetBytes(wire, tc.path+".prompt_cache_breakpoint.mode").String())
		})
	}
}

func TestPrepareResponsesClaudeCacheBreakpoints(t *testing.T) {
	const marked = `[{"role":"developer","content":[{"type":"input_text","text":"rules","prompt_cache_breakpoint":{"mode":"explicit","ttl":"12h"}}]},
	{"role":"user","content":"run"},{"type":"function_call","call_id":"fc","name":"read","arguments":"{}"},
	{"type":"function_call_output","call_id":"fc","output":[{"type":"input_text","text":"result","prompt_cache_breakpoint":{"mode":"explicit"}}]}]`
	const plain = `[{"role":"user","content":"first"},{"role":"assistant","content":"ok"},{"role":"user","content":"again"}]`
	const five = `[{"role":"user","content":[{"type":"input_text","text":"a","prompt_cache_breakpoint":{"mode":"explicit"}},{"type":"input_text","text":"b","prompt_cache_breakpoint":{"mode":"explicit"}},{"type":"input_text","text":"c","prompt_cache_breakpoint":{"mode":"explicit"}},{"type":"input_text","text":"d","prompt_cache_breakpoint":{"mode":"explicit"}},{"type":"input_text","text":"e","prompt_cache_breakpoint":{"mode":"explicit"}}]}]`
	native := constant.GetChannelBaseURL(constant.ChannelTypeAnthropic)
	for _, tc := range []struct {
		name, endpoint, input, extra string
		count                        int
	}{
		{"active boundary", native + "/", marked, `,"prompt_cache_options":{"mode":"explicit"}`, 2},
		{"no inferred writes", native, plain, `,"prompt_cache_key":"shared"`, 0},
		{"no extra boundary", native, marked, "", 2},
		{"limit", native, five, "", 4},
		{"custom endpoint", "https://other.example", marked, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"model":"claude-sonnet-4","input":` + tc.input + tc.extra + "}"
			var req dto.OpenAIResponsesRequest
			require.NoError(t, common.Unmarshal([]byte(raw), &req))
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeAnthropic, ChannelBaseUrl: tc.endpoint, UpstreamModelName: req.Model}}
			out, err := relayconvert.ConvertRequest(t.Context(), info, relaytypes.RelayFormatClaude, &req)
			require.NoError(t, err)
			wire, err := common.Marshal(out.Value)
			require.NoError(t, err)
			if tc.count == 4 {
				require.Len(t, out.Diagnostics, 1)
				assert.Equal(t, "cache_breakpoint_limit", out.Diagnostics[0].Code)
			} else {
				assert.Empty(t, out.Diagnostics)
			}
			assert.False(t, gjson.GetBytes(wire, "cache_control").Exists())
			assert.NotContains(t, string(wire), "prompt_cache_")
			assert.Equal(t, tc.count, strings.Count(string(wire), `"cache_control"`))
			if tc.count == 2 {
				for _, path := range []string{"system.0", "messages.2.content.0"} {
					assert.JSONEq(t, `{"type":"ephemeral"}`, gjson.GetBytes(wire, path+".cache_control").Raw)
				}
				assert.False(t, gjson.GetBytes(wire, "messages.2.content.0.content.0.cache_control").Exists())
			}
		})
	}
}

func TestOpenRouterChatCacheControl(t *testing.T) {
	const marked = `{"model":"alias","system":[{"type":"text","text":"rules","cache_control":{"type":"ephemeral","ttl":"5m"}}],"messages":[{"role":"user","content":[{"type":"text","text":"run","cache_control":{"type":"ephemeral","ttl":"1h"}}]}]}`
	for _, model := range []string{"anthropic/claude-sonnet-4", "qwen/qwen3-coder-plus", "google/gemini-2.5-pro", "openai/gpt-5.6"} {
		t.Run(model, func(t *testing.T) {
			var req dto.ClaudeRequest
			require.NoError(t, common.Unmarshal([]byte(marked), &req))
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenRouter, UpstreamModelName: model}}
			out, err := relayconvert.ConvertRequest(t.Context(), info, relaytypes.RelayFormatOpenAI, &req)
			require.NoError(t, err)
			wire, err := common.Marshal(out.Value)
			require.NoError(t, err)
			assert.Equal(t, "5m", gjson.GetBytes(wire, "messages.0.content.0.cache_control.ttl").String())
			assert.Equal(t, "1h", gjson.GetBytes(wire, "messages.1.content.0.cache_control.ttl").String())
			assert.NotContains(t, string(wire), "prompt_cache_breakpoint")
		})
	}
}
