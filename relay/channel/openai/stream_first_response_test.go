package openai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/c1cadaBob/NexusTok/constant"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenAIStreamFirstResponse(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	for _, tc := range []struct {
		name   string
		choice string
		output bool
	}{
		{"空帧", `{"delta":{"content":null,"tool_calls":[],"audio":{}}}`, false},
		{"无输出", `{"delta":{"content":""},"finish_reason":"content_filter"}`, false},
		{"推理", `{"delta":{"reasoning_content":"计划"}}`, true},
		{"正文空格", `{"delta":{"content":" "}}`, true},
		{"工具", `{"delta":{"tool_calls":[{"index":0,"function":{"name":"read"}}]}}`, true},
		{"补全", `{"text":"ok"}`, true},
		{"其他候选", `{"delta":{}},{"delta":{"refusal":"拒绝"}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Join([]string{
				`data: {"choices":[{"delta":{"role":"assistant","content":""}}]}`,
				`data: {"choices":[` + tc.choice + `]}`,
				`data: {"choices":[],"usage":{"prompt_tokens":11,"completion_tokens":0,"total_tokens":11}}`,
				`data: [DONE]`, "",
			}, "\n\n")
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			stream := true
			info, err := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAI, &dto.GeneralOpenAIRequest{Model: "gpt-test", Stream: &stream}, nil)
			require.NoError(t, err)
			info.ChannelMeta = &relaycommon.ChannelMeta{UpstreamModelName: "gpt-test"}
			info.DisablePing = true
			usage, apiErr := OaiStreamHandler(c, info, &http.Response{Body: io.NopCloser(strings.NewReader(body))})
			require.Nil(t, apiErr)
			require.NotNil(t, usage)
			assert.Equal(t, 11, usage.PromptTokens)
			assert.Equal(t, tc.output, info.HasSendResponse())
			assert.Contains(t, rec.Body.String(), `"role":"assistant"`)
			assert.Contains(t, rec.Body.String(), "[DONE]")
			other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 1, 0, 1)
			if tc.output {
				assert.Contains(t, other.Snapshot(), "frt")
			} else {
				assert.NotContains(t, other.Snapshot(), "frt")
			}
		})
	}
}
