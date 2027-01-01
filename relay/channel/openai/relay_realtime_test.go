package openai

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func realtimeSocketPair(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var upgrade websocket.Upgrader
		conn, err := upgrade.Upgrade(w, r, nil)
		if err == nil {
			accepted <- conn
		}
	}))
	t.Cleanup(server.Close)
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	peer := <-accepted
	t.Cleanup(func() { _ = client.Close(); _ = peer.Close() })
	return client, peer
}

func TestRealtimeUsageAcrossDisconnect(t *testing.T) {
	service.InitTokenEncoders()
	client, downstream := realtimeSocketPair(t)
	upstream, server := realtimeSocketPair(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/realtime", nil)
	info := &relaycommon.RelayInfo{ClientWs: downstream, TargetWs: upstream, IsFirstRequest: true, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-test"}}
	done := make(chan struct{})
	var usage *dto.RealtimeUsage
	var apiErr *types.NewAPIError
	go func() {
		defer close(done)
		apiErr, usage = OpenaiRealtimeHandler(c, info)
	}()
	deadline := time.Now().Add(5 * time.Second)
	require.NoError(t, client.SetReadDeadline(deadline))
	require.NoError(t, server.SetReadDeadline(deadline))
	const instructions = `{"type":"session.update","session":{"instructions":"local input"}}`
	require.NoError(t, client.WriteMessage(websocket.TextMessage, []byte(instructions)))
	_, forwarded, err := server.ReadMessage()
	require.NoError(t, err)
	assert.Equal(t, instructions, string(forwarded))
	const delta = `{"type":"response.audio_transcript.delta","delta":"hello"}`
	const reported = `{"type":"response.done","response":{"usage":{"input_tokens":13,"output_tokens":7,"total_tokens":20,"output_token_details":{"audio_tokens":7}}}}`
	for _, data := range []string{delta, reported, delta, `{"type":"response.done","response":{}}`, delta} {
		require.NoError(t, server.WriteMessage(websocket.TextMessage, []byte(data)))
		_, got, err := client.ReadMessage()
		require.NoError(t, err)
		assert.Equal(t, data, string(got))
	}
	require.NoError(t, server.WriteMessage(websocket.TextMessage, []byte(`{"type":"error","error":{"message":"private-upstream-detail"}}`)))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("实时语音会话未退出")
	}
	require.NotNil(t, apiErr)
	assert.True(t, types.IsSkipRetryError(apiErr))
	assert.NotContains(t, apiErr.Error(), "private-upstream-detail")
	require.NotNil(t, usage)
	text := service.CountTextToken("hello", "gpt-test")
	require.Positive(t, text)
	assert.Equal(t, 13, usage.InputTokens)
	assert.Equal(t, 13, usage.InputTokenDetails.TextTokens)
	assert.Equal(t, 7, usage.OutputTokenDetails.AudioTokens)
	assert.Equal(t, 2*text, usage.OutputTokenDetails.TextTokens)
	assert.Equal(t, 20+2*text, usage.TotalTokens)
}

func TestRealtimeModelAlias(t *testing.T) {
	service.InitTokenEncoders()
	client, downstream := realtimeSocketPair(t)
	upstream, server := realtimeSocketPair(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/realtime", nil)
	info := &relaycommon.RelayInfo{ClientWs: downstream, TargetWs: upstream, OriginModelName: "standard", ChannelMeta: &relaycommon.ChannelMeta{AliasModel: "private", UpstreamModelName: "private"}}
	usage := new(realtimeUsage)
	require.NoError(t, server.SetReadDeadline(time.Now().Add(5*time.Second)))
	require.NoError(t, client.SetReadDeadline(time.Now().Add(5*time.Second)))
	require.Nil(t, usage.forward(c, info, realtimeFrame{client: true, data: []byte(`{"type":"session.update","session":{"model":"standard","instructions":"standard"}}`)}))
	_, data, err := server.ReadMessage()
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"session.update","session":{"model":"private","instructions":"standard"}}`, string(data))
	require.Nil(t, usage.forward(c, info, realtimeFrame{data: []byte(`{"type":"session.created","session":{"model":"private","instructions":"private"}}`)}))
	_, data, err = client.ReadMessage()
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"session.created","session":{"model":"standard","instructions":"private"}}`, string(data))
}
