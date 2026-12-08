//go:build unit

package service

import (
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestApplyNewAPIAnthropicThinkingTemperature_OmitsDeprecatedSampling(t *testing.T) {
	account := &Account{ChannelType: newapiconstant.ChannelTypeAnthropic}
	cases := []struct {
		name string
		body string
	}{
		{
			name: "reasoning_effort",
			body: `{"model":"claude-opus-5-5","temperature":0.2,"top_p":0.9,"top_k":40,"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "reasoning max_tokens",
			body: `{"model":"claude-opus-5-5[1m]","temperature":0,"reasoning":{"max_tokens":2048},"messages":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "thinking suffix",
			body: `{"model":"claude-opus-5-5-thinking","temperature":0.7,"messages":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "opus55 default thinking without signal",
			body: `{"model":"claude-opus-5-5","temperature":0.2,"messages":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "temperature already 1 still omitted",
			body: `{"model":"claude-opus-5-5","temperature":1,"reasoning_effort":"low","messages":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "sonnet 5.5",
			body: `{"model":"claude-sonnet-5-5","temperature":0.4,"top_p":0.99,"messages":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "haiku 5.5 fixed sampling",
			body: `{"model":"claude-haiku-5-5","temperature":0.3,"top_p":0.99,"messages":[{"role":"user","content":"hi"}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := applyNewAPIAnthropicThinkingTemperature(account, gjson.Get(tc.body, "model").String(), []byte(tc.body))
			require.False(t, gjson.GetBytes(got, "temperature").Exists(), string(got))
			require.False(t, gjson.GetBytes(got, "top_p").Exists(), string(got))
			require.False(t, gjson.GetBytes(got, "top_k").Exists(), string(got))
			require.Equal(t, "hi", gjson.GetBytes(got, "messages.0.content").String())
		})
	}
}

func TestApplyNewAPIAnthropicThinkingTemperature_PinsLegacyThinkingTemperature(t *testing.T) {
	account := &Account{ChannelType: newapiconstant.ChannelTypeAnthropic}
	cases := []struct {
		name string
		body string
	}{
		{
			name: "reasoning.effort xhigh",
			body: `{"model":"claude-sonnet-4-5","temperature":0.3,"reasoning":{"effort":"xhigh"},"messages":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "thinking.type adaptive",
			body: `{"model":"claude-sonnet-4-5","temperature":0.4,"thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "reasoning_effort max",
			body: `{"model":"claude-sonnet-4-5","temperature":0.5,"reasoning_effort":"max","messages":[{"role":"user","content":"hi"}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := applyNewAPIAnthropicThinkingTemperature(account, gjson.Get(tc.body, "model").String(), []byte(tc.body))
			require.InDelta(t, 1.0, gjson.GetBytes(got, "temperature").Float(), 1e-9)
			require.Equal(t, "hi", gjson.GetBytes(got, "messages.0.content").String())
		})
	}
}

func TestApplyNewAPIAnthropicThinkingTemperature_LeavesUnconstrainedRequests(t *testing.T) {
	anthropic := &Account{ChannelType: newapiconstant.ChannelTypeAnthropic}
	other := &Account{ChannelType: newapiconstant.ChannelTypeOpenAI}
	cases := []struct {
		name    string
		account *Account
		body    string
	}{
		{
			name:    "non-opus without thinking signal",
			account: anthropic,
			body:    `{"model":"claude-sonnet-4-5","temperature":0.2,"messages":[]}`,
		},
		{
			name:    "temperature omitted on opus55",
			account: anthropic,
			body:    `{"model":"claude-opus-5-5","reasoning_effort":"medium","messages":[]}`,
		},
		{
			name:    "non-claude model",
			account: anthropic,
			body:    `{"model":"gpt-6-luna","temperature":0.2,"reasoning_effort":"high","messages":[]}`,
		},
		{
			name:    "non-anthropic channel",
			account: other,
			body:    `{"model":"claude-opus-5-5","temperature":0.2,"reasoning_effort":"high","messages":[]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.body)
			got := applyNewAPIAnthropicThinkingTemperature(tc.account, gjson.Get(tc.body, "model").String(), raw)
			require.JSONEq(t, tc.body, string(got))
		})
	}
}
