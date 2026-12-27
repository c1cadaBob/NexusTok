package helper

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResolveIncomingBillingExprRequestInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := []byte(`{"service_tier":"fast"}`)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses/compact", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
	info := &relaycommon.RelayInfo{RequestHeaders: map[string]string{"X-Tier": "fast"}}

	first, err := ResolveIncomingBillingExprRequestInput(ctx, info, false)
	require.NoError(t, err)
	assert.Nil(t, first.Body)
	_, stored := ctx.Get(common.KeyBodyStorage)
	assert.False(t, stored)
	info.BillingRequestInput = &first
	info.RequestHeaders["X-Tier"] = "slow"
	info.RequestHeaders["X-Later"] = "1"

	second, err := ResolveIncomingBillingExprRequestInput(ctx, info, true)
	require.NoError(t, err)
	assert.Equal(t, body, second.Body)
	assert.Equal(t, map[string]string{"X-Tier": "fast", "X-Later": "1"}, second.Headers)
	assert.NotContains(t, first.Headers, "X-Later")

	info.BillingRequestInput = &second
	third, err := ResolveIncomingBillingExprRequestInput(nil, info, true)
	require.NoError(t, err)
	require.Equal(t, body, third.Body)
	third.Body[0] = '!'
	assert.Equal(t, byte('{'), second.Body[0])
	last, err := ResolveIncomingBillingExprRequestInput(ctx, info, false)
	require.NoError(t, err)
	assert.Nil(t, last.Body)
}

func TestBuildBillingExprRequestInputFromRequest(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{
		Model:  "gemini-3.1-pro-preview",
		Stream: lo.ToPtr(true),
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: "hi",
			},
		},
		MaxTokens: lo.ToPtr(uint(3000)),
	}

	input, err := BuildBillingExprRequestInputFromRequest(request, map[string]string{
		"Content-Type": "application/json",
		"X-Test":       "1",
	})
	require.NoError(t, err)
	require.Equal(t, "application/json", input.Headers["Content-Type"])
	require.Equal(t, "1", input.Headers["X-Test"])
	require.True(t, gjson.GetBytes(input.Body, "stream").Bool())
	require.Equal(t, "user", gjson.GetBytes(input.Body, "messages.0.role").String())
	require.Equal(t, float64(3000), gjson.GetBytes(input.Body, "max_tokens").Float())
}
