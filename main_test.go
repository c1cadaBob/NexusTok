package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelBalanceInterval(t *testing.T) {
	for _, raw := range []string{"", "0", "-1"} {
		interval, err := channelBalanceInterval(raw)
		require.NoError(t, err)
		assert.Zero(t, interval)
	}
	interval, err := channelBalanceInterval("30")
	require.NoError(t, err)
	assert.Equal(t, 30*time.Minute, interval)
	for _, raw := range []string{"30s", "153722868", "9223372036854775808"} {
		_, err := channelBalanceInterval(raw)
		require.Error(t, err)
	}
}

func TestShutdownWaitsForAccountingAndRejectsNewRequests(t *testing.T) {
	entered, finish := make(chan struct{}), make(chan struct{})
	d := &httpAccountingDrain{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-finish })}
	go d.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, d.Drain(ctx), context.Canceled)
	recorder := httptest.NewRecorder()
	d.ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	close(finish)
	require.NoError(t, d.Drain(context.Background()))
}
