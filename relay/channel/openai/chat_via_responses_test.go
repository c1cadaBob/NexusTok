package openai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	relayconstant "github.com/c1cadaBob/NexusTok/relay/constant"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newResponsesChatTestContext(t *testing.T, body string, isStream bool) (*gin.Context, *httptest.ResponseRecorder, *http.Response, *relaycommon.RelayInfo) {
	t.Helper()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Set(common.RequestIdKey, "responses-test")

	resp := &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta:        &relaycommon.ChannelMeta{UpstreamModelName: "gpt-test"},
		IsStream:           isStream,
		RelayFormat:        types.RelayFormatOpenAI,
		ShouldIncludeUsage: true,
		DisablePing:        true,
	}
	return c, recorder, resp, info
}

func TestOaiResponsesToChatStreamHandlerConvertsSSEOrderAndUsage(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-test","created_at":1710000000}}`,
		`data: {"type":"response.output_text.delta","delta":"hello"}`,
		`data: {"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"lookup"}}`,
		`data: {"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"q\":\"x\"}"}`,
		`data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	c, recorder, resp, info := newResponsesChatTestContext(t, body, true)

	usage, err := OaiResponsesToChatStreamHandler(c, info, resp)
	require.Nil(t, err)
	require.NotNil(t, usage)
	require.Equal(t, 2, usage.PromptTokens)
	require.Equal(t, 3, usage.CompletionTokens)
	require.Equal(t, 5, usage.TotalTokens)

	got := recorder.Body.String()
	require.Equal(t, "text/event-stream", recorder.Header().Get("Content-Type"))
	require.Contains(t, got, `"role":"assistant"`)
	require.Contains(t, got, `"content":"hello"`)
	require.Contains(t, got, `"name":"lookup"`)
	require.Contains(t, got, `"arguments":"{\"q\":\"x\"}"`)
	require.Contains(t, got, `"finish_reason":"tool_calls"`)
	require.Contains(t, got, `"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5`)
	require.Contains(t, got, `data: [DONE]`)
	requireOrderedSubstrings(t, got,
		`"role":"assistant"`,
		`"content":"hello"`,
		`"name":"lookup"`,
		`"arguments":"{\"q\":\"x\"}"`,
		`"finish_reason":"tool_calls"`,
		`"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5`,
		`data: [DONE]`,
	)
}

func TestResponsesToGeminiStreamUsage(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })

	body := `data: {"type":"response.created","response":{"usage":{"input_tokens":20,"input_tokens_details":{"cached_tokens":7}}}}

data: {"type":"response.output_text.delta","delta":"hello"}

data: {"type":"response.completed","response":{"status":"completed","usage":{"output_tokens":9,"output_tokens_details":{"reasoning_tokens":4}}}}

`
	c, recorder, resp, info := newResponsesChatTestContext(t, body, true)
	info.RelayFormat = types.RelayFormatGemini
	info.SetEstimatePromptTokens(2)
	usage, err := OaiResponsesToChatStreamHandler(c, info, resp)
	require.Nil(t, err)
	billed := service.GenerationUsage(info, usage)
	require.NotNil(t, billed)
	assert.Equal(t, 20, billed.PromptTokens)
	assert.Equal(t, 9, billed.CompletionTokens)
	assert.Equal(t, 7, billed.PromptTokensDetails.CachedTokens)

	var terminal *dto.GeminiUsageMetadata
	for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var chunk dto.GeminiChatResponse
		require.NoError(t, common.UnmarshalJsonStr(data, &chunk))
		if len(chunk.Candidates) > 0 && chunk.Candidates[0].FinishReason != nil {
			terminal = &chunk.UsageMetadata
		}
	}
	require.NotNil(t, terminal)
	assert.Equal(t, 20, terminal.PromptTokenCount)
	assert.Equal(t, 5, terminal.CandidatesTokenCount)
	assert.Equal(t, 4, terminal.ThoughtsTokenCount)
	assert.Equal(t, 7, terminal.CachedContentTokenCount)
	assert.Equal(t, 29, terminal.TotalTokenCount)
}

func TestOaiResponsesToChatStreamHandlerConvertsClaudeSSETerminalsAndUsage(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-test","created_at":1710000000}}`,
		`data: {"type":"response.output_text.delta","delta":"hello"}`,
		`data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	c, recorder, resp, info := newResponsesChatTestContext(t, body, true)
	info.RelayFormat = types.RelayFormatClaude

	usage, err := OaiResponsesToChatStreamHandler(c, info, resp)
	require.Nil(t, err)
	require.NotNil(t, usage)
	assert.Equal(t, 2, usage.PromptTokens)
	assert.Equal(t, 3, usage.CompletionTokens)
	assert.Equal(t, 5, usage.TotalTokens)

	got := recorder.Body.String()
	assert.Equal(t, "text/event-stream", recorder.Header().Get("Content-Type"))
	assert.Equal(t, 1, strings.Count(got, "event: message_start\n"))
	assert.Equal(t, 1, strings.Count(got, "event: content_block_stop\n"))
	assert.Equal(t, 1, strings.Count(got, "event: message_delta\n"))
	assert.Equal(t, 1, strings.Count(got, "event: message_stop\n"))

	messageDeltaFrame := ""
	for frame := range strings.SplitSeq(got, "\n\n") {
		if strings.HasPrefix(frame, "event: message_delta\n") {
			messageDeltaFrame = frame
			break
		}
	}
	require.NotEmpty(t, messageDeltaFrame)
	assert.Contains(t, messageDeltaFrame, `"type":"message_delta"`)
	assert.Contains(t, messageDeltaFrame, `"stop_reason":"end_turn"`)
	assert.Contains(t, messageDeltaFrame, `"input_tokens":2`)
	assert.Contains(t, messageDeltaFrame, `"output_tokens":3`)
	requireOrderedSubstrings(t, got,
		"event: message_start\n",
		"event: content_block_stop\n",
		"event: message_delta\n",
		"event: message_stop\n",
	)
}

func TestResponsesReasoningOnlyPreservesEstimatedUsage(t *testing.T) {
	const response = `{"model":"gpt-test","status":"incomplete","output":[{"type":"reasoning","content":[{"type":"reasoning_text","text":"plan only"}]}]}`
	for _, tc := range []struct {
		name, body string
	}{
		{"json", response},
		{"buffered", "data: " + `{"type":"response.incomplete","response":` + response + "}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w, resp, info := newResponsesChatTestContext(t, tc.body, false)
			info.SetEstimatePromptTokens(7)
			handle := OaiResponsesToChatBufferedStreamHandler
			if tc.name == "json" {
				resp.Header.Set("Content-Type", "application/json")
				handle = OaiResponsesToChatHandler
			}
			usage, err := handle(c, info, resp)
			require.Nil(t, err)
			require.NotNil(t, usage)
			var chat dto.OpenAITextResponse
			require.NoError(t, common.Unmarshal(w.Body.Bytes(), &chat))
			require.Len(t, chat.Choices, 1)
			choice := chat.Choices[0]
			assert.Empty(t, choice.Message.StringContent())
			assert.Equal(t, "plan only", choice.Message.GetReasoningContent())
			assert.Equal(t, "length", choice.FinishReason)
			assert.Equal(t, 7, usage.PromptTokens)
			estimated := service.EstimateTokenByModel(info.UpstreamModelName, "plan only")
			assert.Positive(t, estimated)
			assert.Equal(t, estimated, usage.CompletionTokens)
			assert.Equal(t, 7+estimated, usage.TotalTokens)
			assert.Equal(t, usage.TotalTokens, chat.Usage.TotalTokens)
		})
	}
}

func TestOaiResponsesToChatBufferedStreamHandlerReturnsJSONFromSSE(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	body := strings.Join([]string{
		`data: {"type":"response.output_text.delta","delta":"buffered text"}`,
		`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"lookup"}}`,
		`data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"q\":\"x\"}"}`,
		`data: {"type":"response.done","response":{"model":"gpt-test","status":"completed","usage":{"input_tokens":1,"output_tokens":2,"total_tokens":3}}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	c, recorder, resp, info := newResponsesChatTestContext(t, body, false)

	usage, err := OaiResponsesToChatBufferedStreamHandler(c, info, resp)
	require.Nil(t, err)
	require.NotNil(t, usage)
	require.Equal(t, 3, usage.TotalTokens)

	got := recorder.Body.String()
	require.NotContains(t, got, `data:`)
	require.Contains(t, got, `"object":"chat.completion"`)
	require.Contains(t, got, `"content":"buffered text"`)
	require.Contains(t, got, `"name":"lookup"`)
	require.Contains(t, got, `"arguments":"{\"q\":\"x\"}"`)
	require.Contains(t, got, `"finish_reason":"tool_calls"`)
}

func TestResponsesBufferedToolRecoveryByFormat(t *testing.T) {
	const text = `{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"answer"}]}`
	const pre = "data: " + `{"type":"response.output_item.done","output_index":0,"item":` + text + "}\n\n" +
		"data: " + `{"type":"response.output_item.done","output_index":1,"item":{"type":"custom_tool_call","id":"fc","call_id":"call","name":"read","input":"raw input"}}` + "\n\n"
	for _, tc := range []struct {
		name                  string
		format                types.RelayFormat
		event, status, finish string
	}{
		{"Chat preserves custom input", types.RelayFormatOpenAI, "response.completed", `"completed"`, `"finish_reason":"tool_calls"`},
		{"Claude cannot return custom results", types.RelayFormatClaude, "response.completed", `"completed"`, `"stop_reason":"end_turn"`},
		{"incomplete with null status", types.RelayFormatOpenAI, "response.incomplete", "null", `"finish_reason":"length"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := pre + "data: " + `{"type":"` + tc.event + `","response":{"status":` + tc.status + `,"output":[` + text + "]}}\n\n"
			c, w, resp, info := newResponsesChatTestContext(t, body, false)
			info.RelayFormat = tc.format
			_, apiErr := OaiResponsesToChatBufferedStreamHandler(c, info, resp)
			require.Nil(t, apiErr)
			got := w.Body.String()
			assert.Contains(t, got, tc.finish)
			assert.Contains(t, got, "answer")
			if tc.event == "response.completed" && tc.format == types.RelayFormatOpenAI {
				assert.Contains(t, got, "raw input")
			} else {
				assert.NotContains(t, got, `"name":"read"`)
			}
		})
	}
}

func TestOaiResponsesToChatBufferedStreamHandlerPreservesInterleavedClaudeContent(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	body := strings.Join([]string{
		`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[]}}`,
		`data: {"type":"response.reasoning_summary_text.delta","output_index":0,"item_id":"rs_1","delta":"**Planning file inspection**"}`,
		`data: {"type":"response.output_item.added","output_index":1,"item":{"type":"message","id":"msg_1","role":"assistant","content":[]}}`,
		`data: {"type":"response.output_text.delta","output_index":1,"item_id":"msg_1","delta":"I’ll inspect the starter repository."}`,
		`data: {"type":"response.output_item.added","output_index":2,"item":{"type":"reasoning","id":"rs_2","summary":[]}}`,
		`data: {"type":"response.reasoning_summary_text.delta","output_index":2,"item_id":"rs_2","delta":"**Clarifying environment task requirements**"}`,
		`data: {"type":"response.output_item.added","output_index":3,"item":{"type":"message","id":"msg_2","role":"assistant","content":[]}}`,
		`data: {"type":"response.output_text.delta","output_index":3,"item_id":"msg_2","delta":"What would you like me to build?"}`,
		`data: {"type":"response.done","response":{"id":"resp_1","model":"gpt-test","status":"completed","usage":{"input_tokens":1,"output_tokens":2,"total_tokens":3}}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	c, recorder, resp, info := newResponsesChatTestContext(t, body, false)
	info.RelayFormat = types.RelayFormatClaude

	usage, apiErr := OaiResponsesToChatBufferedStreamHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 3, usage.TotalTokens)

	var claudeResponse dto.ClaudeResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &claudeResponse))
	require.Len(t, claudeResponse.Content, 4)
	assert.Equal(t, []string{"thinking", "text", "thinking", "text"}, []string{
		claudeResponse.Content[0].Type,
		claudeResponse.Content[1].Type,
		claudeResponse.Content[2].Type,
		claudeResponse.Content[3].Type,
	})
	require.NotNil(t, claudeResponse.Content[0].Thinking)
	require.NotNil(t, claudeResponse.Content[2].Thinking)
	assert.Equal(t, "**Planning file inspection**", *claudeResponse.Content[0].Thinking)
	assert.Equal(t, "I’ll inspect the starter repository.", claudeResponse.Content[1].GetText())
	assert.Equal(t, "**Clarifying environment task requirements**", *claudeResponse.Content[2].Thinking)
	assert.Equal(t, "What would you like me to build?", claudeResponse.Content[3].GetText())
}

func TestOaiChatToResponsesStreamHandlerConvertsSSEOrderAndUsage(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	body := strings.Join([]string{
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","created":1710000000,"model":"gpt-test","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","created":1710000000,"model":"gpt-test","choices":[{"index":0,"delta":{"content":"hello"},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","created":1710000000,"model":"gpt-test","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"lookup"}}]},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","created":1710000000,"model":"gpt-test","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"q\":\"x\"}"}}]},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","created":1710000000,"model":"gpt-test","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","created":1710000000,"model":"gpt-test","choices":[],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	c, recorder, resp, info := newResponsesChatTestContext(t, body, true)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	usage, err := OaiChatToResponsesStreamHandler(c, info, resp)
	require.Nil(t, err)
	require.NotNil(t, usage)
	require.Equal(t, 2, usage.PromptTokens)
	require.Equal(t, 3, usage.CompletionTokens)
	require.Equal(t, 5, usage.TotalTokens)

	got := recorder.Body.String()
	require.Equal(t, "text/event-stream", recorder.Header().Get("Content-Type"))
	require.Contains(t, got, `event: response.created`)
	require.Contains(t, got, `event: response.output_text.delta`)
	require.Contains(t, got, `"delta":"hello"`)
	require.Contains(t, got, `event: response.function_call_arguments.delta`)
	require.Contains(t, got, `"delta":"{\"q\":\"x\"}"`)
	require.Contains(t, got, `event: response.completed`)
	require.Contains(t, got, `"input_tokens":2`)
	require.Contains(t, got, `"output_tokens":3`)
	requireOrderedSubstrings(t, got,
		`event: response.created`,
		`event: response.output_item.added`,
		`event: response.output_text.delta`,
		`event: response.output_item.added`,
		`event: response.function_call_arguments.delta`,
		`event: response.output_text.done`,
		`event: response.function_call_arguments.done`,
		`event: response.completed`,
	)
}

func requireOrderedSubstrings(t *testing.T, s string, parts ...string) {
	t.Helper()

	offset := 0
	for _, part := range parts {
		idx := strings.Index(s[offset:], part)
		require.NotEqualf(t, -1, idx, "missing %q after byte offset %d", part, offset)
		offset += idx + len(part)
	}
}

func TestStreamDeliveryAndErrorSettlement(t *testing.T) {
	service.InitTokenEncoders()
	old := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = old })
	const text = `data: {"type":"response.output_text.delta","delta":"partial"}`
	const failure = `data: {"type":"response.failed","response":{"status":"failed","error":{"message":"private-upstream-detail"},"usage":{"input_tokens":17,"output_tokens":4,"total_tokens":21}}}`
	const chatText = `data: {"id":"chat-1","model":"gpt-test","choices":[{"index":0,"delta":{"content":"partial"}}]}`
	const chatError = `data: {"error":{"type":"server_error","message":"private-upstream-detail"}}`
	for _, tc := range []struct {
		name                       string
		handle                     func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
		frames                     []string
		started, partial, reported bool
	}{
		{"上游首帧报错", OaiResponsesStreamHandler, []string{failure}, false, false, false},
		{"顶层错误", OaiResponsesToChatStreamHandler, []string{`data: {"type":"error","message":"private-upstream-detail"}`}, false, false, false},
		{"完成事件含失败状态", OaiResponsesStreamHandler, []string{`data: {"type":"response.completed","response":{"status":"failed"}}`}, false, false, false},
		{"只有创建事件", OaiResponsesStreamHandler, []string{`data: {"type":"response.created","response":{"id":"r"}}`, failure}, true, false, false},
		{"正文后失败保留用量", OaiResponsesStreamHandler, []string{text, failure}, true, true, true},
		{"转换流失败", OaiResponsesToChatStreamHandler, []string{text, failure}, true, true, true},
		{"正文后直接断流", OaiResponsesStreamHandler, []string{text}, true, true, false},
		{"缓冲流无终帧", OaiResponsesToChatBufferedStreamHandler, []string{text}, false, false, false},
		{"聊天转响应后失败", OaiChatToResponsesStreamHandler, []string{chatText, chatError}, true, true, false},
		{"聊天部分交付", OaiStreamHandler, []string{chatText, chatError}, true, true, false},
		{"聊天直接断流", OaiStreamHandler, []string{chatText}, true, true, false},
		{"聊天损坏尾帧", OaiStreamHandler, []string{chatText, "data: {", "data: [DONE]"}, true, true, false},
		{"响应无类型错误", OaiResponsesStreamHandler, []string{chatError}, false, false, false},
		{"聊天首帧失败", OaiStreamHandler, []string{chatError}, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w, resp, info := newResponsesChatTestContext(t, strings.Join(tc.frames, "\n\n")+"\n\n", true)
			info.RelayMode = relayconstant.RelayModeChatCompletions
			info.SetEstimatePromptTokens(8)
			usage, err := tc.handle(c, info, resp)
			require.NotNil(t, err)
			assert.Equal(t, tc.started, types.IsSkipRetryError(err))
			assert.Equal(t, tc.started, c.Writer.Written())
			if tc.partial {
				require.NotNil(t, info.PartialStreamUsage)
				require.NotNil(t, usage)
				if tc.reported {
					assert.Equal(t, 17, usage.PromptTokens)
					assert.Equal(t, 4, usage.CompletionTokens)
				} else {
					assert.Positive(t, usage.CompletionTokens)
				}
			} else {
				assert.Nil(t, info.PartialStreamUsage)
			}
			if tc.started {
				helper.StreamErrorEvent(c, types.RelayFormatOpenAIResponses)
				assert.Equal(t, 1, strings.Count(w.Body.String(), "event: error"))
			}
			assert.NotContains(t, w.Body.String(), "private-upstream-detail")
			assert.NotContains(t, w.Body.String(), "[DONE]")
			assert.NotContains(t, w.Body.String(), "response.completed")
		})
	}
}

type failedStreamWriter struct{ gin.ResponseWriter }

func (w failedStreamWriter) Write(data []byte) (int, error) { return 0, io.ErrClosedPipe }

func TestFailedFirstWriteDoesNotChargeOrRetry(t *testing.T) {
	old := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	defer func() { constant.StreamingTimeout = old }()
	c, _, resp, info := newResponsesChatTestContext(t, `data: {"type":"response.output_text.delta","delta":"not delivered"}`+"\n\n", true)
	c.Writer = failedStreamWriter{c.Writer}
	usage, apiErr := OaiResponsesStreamHandler(c, info, resp)
	require.NotNil(t, apiErr)
	assert.Equal(t, 499, apiErr.StatusCode)
	assert.True(t, types.IsSkipRetryError(apiErr))
	assert.Nil(t, usage)
	assert.Nil(t, info.PartialStreamUsage)
}

func TestBufferedResponsesMergePromptOnlyTerminal(t *testing.T) {
	const (
		early  = `data: {"type":"response.in_progress","response":{"usage":{"input_tokens":7,"input_tokens_details":{"cached_tokens":4},"output_tokens":12,"total_tokens":19}}}` + "\n"
		prefix = `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":9,"total_tokens":9`
		end    = `},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}]}}` + "\n"
	)
	for _, tc := range []struct {
		name, previous, details string
		cached, output          int
		estimated               bool
	}{
		{"terminal updates cache", early, `,"input_tokens_details":{"cached_tokens":3}`, 3, 12, false},
		{"omitted cache preserves snapshot", early, "", 4, 12, false},
		{"explicit zero clears cache", early, `,"input_tokens_details":{"cached_tokens":0}`, 0, 12, false},
		{"estimated output", "", "", 0, service.EstimateTokenByModel("gpt-test", "OK"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w, resp, info := newResponsesChatTestContext(t, tc.previous+prefix+tc.details+end, false)
			usage, err := OaiResponsesToChatBufferedStreamHandler(c, info, resp)
			require.Nil(t, err)
			var result dto.OpenAITextResponse
			require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
			for _, u := range []*dto.Usage{usage, &result.Usage} {
				require.NotNil(t, u)
				assert.Equal(t, 9, u.PromptTokens)
				assert.Equal(t, tc.cached, u.PromptTokensDetails.CachedTokens)
				assert.Equal(t, tc.output, u.CompletionTokens)
				assert.Equal(t, 9+tc.output, u.TotalTokens)
			}
			assert.Equal(t, tc.estimated, common.GetContextKeyBool(c, constant.ContextKeyLocalCountTokens))
		})
	}
}

func TestBufferedResponsesEstimateIncludesRecoveredMessage(t *testing.T) {
	const body = `data: {"type":"response.output_text.delta","output_index":0,"item_id":"m1","delta":"Hello"}
data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"Hello"}]}}
data: {"type":"response.output_item.done","output_index":1,"item":{"type":"message","id":"m2","role":"assistant","content":[{"type":"output_text","text":"Here is the rest of the answer."}]}}
data: {"type":"response.completed","response":{"status":"completed","output":[]}}
`
	c, w, resp, info := newResponsesChatTestContext(t, body, false)
	usage, err := OaiResponsesToChatBufferedStreamHandler(c, info, resp)
	require.Nil(t, err)
	var result dto.OpenAITextResponse
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
	require.Len(t, result.Choices, 1)
	answer := result.Choices[0].Message.StringContent()
	assert.Equal(t, "Hello\n\nHere is the rest of the answer.", answer)
	want := service.EstimateTokenByModel(info.UpstreamModelName, answer)
	assert.Equal(t, want, usage.CompletionTokens)
	assert.Equal(t, want, result.Usage.CompletionTokens)
	assert.True(t, common.GetContextKeyBool(c, constant.ContextKeyLocalCountTokens))
}
