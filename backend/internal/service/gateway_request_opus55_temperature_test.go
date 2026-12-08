//go:build unit

package service

import (
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpus55Temperature_OmittedNotPinned(t *testing.T) {
	// Anthropic Opus 5.5 / API 2026-10-21 reject any temperature field,
	// including 1. Normalize by omitting rather than local 400 or pin-to-1.
	body := []byte(`{"model":"claude-opus-5-5","temperature":0.2,"messages":[{"role":"user","content":"hi"}]}`)
	require.NoError(t, validateClaude55Request(body, "claude-opus-5-5"))

	got := applyNewAPIAnthropicThinkingTemperature(
		&Account{ChannelType: newapiconstant.ChannelTypeAnthropic},
		"claude-opus-5-5",
		body,
	)
	require.False(t, gjson.GetBytes(got, "temperature").Exists(), string(got))
	require.Equal(t, "hi", gjson.GetBytes(got, "messages.0.content").String())
}
