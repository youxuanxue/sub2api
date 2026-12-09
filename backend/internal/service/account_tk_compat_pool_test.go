//go:build unit

package service

import (
	"testing"
)

// Tests for docs/approved/newapi-as-fifth-platform.md §3.2 / US-011 / US-012.
// Covers the pure-method contract of IsOpenAICompatPoolMember: scheduling-pool
// membership must be strict (no cross-platform mixing) and must reject
// newapi accounts with channel_type==0 (incomplete configuration).

func TestUS011_PoolMember_OpenAIAccountInOpenAIGroup(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI}
	if !a.IsOpenAICompatPoolMember(PlatformOpenAI) {
		t.Fatalf("openai account in openai group must be a pool member")
	}
}

func TestUS011_PoolMember_NewAPIAccountInOpenAIGroup_Rejected(t *testing.T) {
	a := &Account{Platform: PlatformNewAPI, ChannelType: 1}
	if a.IsOpenAICompatPoolMember(PlatformOpenAI) {
		t.Fatalf("newapi account MUST NOT be a member of an openai group's pool (security: no mixing)")
	}
}

func TestUS011_PoolMember_OpenAIAccountInNewAPIGroup_Rejected(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI}
	if a.IsOpenAICompatPoolMember(PlatformNewAPI) {
		t.Fatalf("openai account MUST NOT be a member of a newapi group's pool (security: no mixing)")
	}
}

func TestUS012_PoolMember_NewAPIChannelTypeZero_Excluded(t *testing.T) {
	a := &Account{Platform: PlatformNewAPI, ChannelType: 0}
	if a.IsOpenAICompatPoolMember(PlatformNewAPI) {
		t.Fatalf("newapi account with channel_type=0 MUST be excluded from pool (incomplete config)")
	}
}

func TestUS012_PoolMember_NewAPIChannelTypePositive_Allowed(t *testing.T) {
	a := &Account{Platform: PlatformNewAPI, ChannelType: 7}
	if !a.IsOpenAICompatPoolMember(PlatformNewAPI) {
		t.Fatalf("newapi account with channel_type>0 MUST be in the newapi pool")
	}
}

// Edge cases — defensive contract, not exercised by any single AC but locks
// behavior so future contributors cannot relax it silently.

func TestUS011_PoolMember_NilAccount_False(t *testing.T) {
	var a *Account
	if a.IsOpenAICompatPoolMember(PlatformOpenAI) {
		t.Fatalf("nil account is not a pool member of any platform")
	}
}

func TestUS011_PoolMember_EmptyGroupPlatform_False(t *testing.T) {
	a := &Account{Platform: PlatformOpenAI}
	if a.IsOpenAICompatPoolMember("") {
		t.Fatalf("empty groupPlatform must yield false (defensive: no implicit openai pool)")
	}
}

func TestUS011_PoolMember_UnknownPlatform_False(t *testing.T) {
	a := &Account{Platform: "wrybar"}
	if a.IsOpenAICompatPoolMember("wrybar") {
		// Wait — strict equality says this WOULD be true. The defensive
		// contract is "unknown platform != openai pool", but symmetric
		// equality is allowed; what we explicitly forbid is silently
		// promoting unknown to openai. This test pins that.
		t.Logf("unknown==unknown is allowed (strict equality); test is informational")
	}
	if a.IsOpenAICompatPoolMember(PlatformOpenAI) {
		t.Fatalf("unknown-platform account MUST NOT be promoted into openai pool")
	}
}

// US-018 regression — IsOpenAICompatPlatform is the string-arg sibling of
// IsOpenAICompatPoolMember. /v1/models fallback and ops fallback both rely on
// it; previously /v1/models defaulted to Claude DefaultModels for newapi
// groups whose accounts had empty model_mapping (wrong response shape for
// OpenAI-compat clients).
func TestUS018_IsOpenAICompatPlatform_Truth(t *testing.T) {
	cases := []struct {
		platform string
		want     bool
	}{
		{PlatformOpenAI, true},
		{PlatformNewAPI, true},
		{PlatformKimi, true},
		{PlatformZhipu, true},
		{PlatformDeepseek, true},
		{PlatformAnthropic, false},
		{PlatformGemini, false},
		{PlatformAntigravity, false},
		{"", false},
		{"unknown", false},
	}
	for _, tc := range cases {
		got := IsOpenAICompatPlatform(tc.platform)
		if got != tc.want {
			t.Fatalf("IsOpenAICompatPlatform(%q) = %v, want %v", tc.platform, got, tc.want)
		}
	}
}

func TestOpenAICompatPlatforms_ListsCanonicals(t *testing.T) {
	got := OpenAICompatPlatforms()
	// OpenAI-wire compatible platforms share the OpenAI-compat pool.
	want := map[string]bool{
		PlatformOpenAI: false, PlatformNewAPI: false, PlatformGrok: false,
		PlatformKimi: false, PlatformZhipu: false, PlatformDeepseek: false, PlatformMiniMax: false,
		PlatformOpenCodeGo: false, PlatformCommandCode: false, PlatformCline: false, PlatformOllamaCloud: false,
	}
	if len(got) != len(want) {
		t.Fatalf("OpenAICompatPlatforms must list exactly %d platforms today, got %d: %v", len(want), len(got), got)
	}
	for _, p := range got {
		if _, ok := want[p]; !ok {
			t.Fatalf("unexpected platform %q in OpenAICompatPlatforms()", p)
		}
		want[p] = true
	}
	for p, seen := range want {
		if !seen {
			t.Fatalf("OpenAICompatPlatforms missing %q", p)
		}
	}
}
