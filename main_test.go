package main

import (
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
