package antigravity

import (
	"encoding/json"
	"testing"
)

func TestDefaultModels_StructuralMetadata(t *testing.T) {
	t.Parallel()

	models := DefaultModels()
	byID := make(map[string]ClaudeModel, len(models))
	for _, m := range models {
		if m.ID == "" {
			t.Fatal("default model IDs must not be empty")
		}
		if m.Type != "model" {
			t.Fatalf("default model %q must use type=model", m.ID)
		}
		if m.DisplayName == "" {
			t.Fatalf("default model %q must have display metadata", m.ID)
		}
		if _, exists := byID[m.ID]; exists {
			t.Fatalf("duplicate default model %q", m.ID)
		}
		byID[m.ID] = m
	}

	if len(byID) == 0 {
		t.Fatal("DefaultModels must not be empty")
	}

	// Converged Google public request surface advertised by /antigravity models.
	for _, id := range []string{
		"gemini-3.8-flash",
		"gemini-4-argon",
		"gemini-4-carbon",
		"gemini-4-hydrogen",
		"gemini-4-neon",
		"gemini-helium",
		"gemini-3-flash",
		"gemini-3.1-flash-image",
		"nano-2",
		"nano-banana-2",
	} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("DefaultModels missing converged id %q", id)
		}
	}
	for _, retired := range []string{
		"gemini-3.6-flash",
		"gemini-3.5-flash-lite",
		"gemini-3-pro-image",
		"nano-pro",
		"gemini-2.5-flash",
		"gemini-2.5-pro",
		"gemini-pro-agent",
		"claude-sonnet-4-6",
		"claude-opus-4-6-thinking",
	} {
		if _, ok := byID[retired]; ok {
			t.Fatalf("DefaultModels must not advertise retired/out-of-floor id %q", retired)
		}
	}

	meta := ModelMetadata()
	metaByID := make(map[string]ClaudeModel, len(meta))
	for _, m := range meta {
		metaByID[m.ID] = m
	}
	for _, id := range []string{"claude-sonnet-4-6", "claude-opus-4-6-thinking", "gemini-3.8-flash"} {
		if _, ok := metaByID[id]; !ok {
			t.Fatalf("ModelMetadata missing id %q for custom-mapping display", id)
		}
	}
}

func TestDefaultGeminiModels_UsesGeminiShape(t *testing.T) {
	t.Parallel()

	models := DefaultGeminiModels()
	if len(models) == 0 {
		t.Fatal("DefaultGeminiModels must not be empty")
	}
	for _, m := range models {
		if m.Name == "" || len(m.Name) < len("models/") || m.Name[:len("models/")] != "models/" {
			t.Fatalf("Gemini model must use models/ name shape, got %+v", m)
		}
		if len(m.SupportedGenerationMethods) == 0 {
			t.Fatalf("Gemini model %q must advertise generation methods", m.Name)
		}
	}
}

func TestClaudeContentItem_ThinkingAlwaysHasSignature(t *testing.T) {
	t.Parallel()

	data, err := json.Marshal(ClaudeContentItem{Type: "thinking", Thinking: "plan"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), `{"thinking":"plan","signature":"","type":"thinking"}`; got != want {
		t.Fatalf("thinking block = %s, want %s", got, want)
	}

	data, err = json.Marshal(ClaudeContentItem{Type: "text", Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), `{"type":"text","text":"hi"}`; got != want {
		t.Fatalf("text block = %s, want %s", got, want)
	}
}

func TestIsGeminiReasoningModel_IncludesProAgent(t *testing.T) {
	t.Parallel()

	if !IsGeminiReasoningModel("gemini-4-carbon") {
		t.Fatal("expected Carbon to be recognized as a Gemini reasoning model")
	}
	if !IsGeminiReasoningModel("gemini-pro-agent") {
		t.Fatal("expected gemini-pro-agent to be recognized as a Gemini reasoning model")
	}
	if !IsGeminiReasoningModel("gemini-3.8-flash-high") {
		t.Fatal("expected gemini-3.8-flash-high to be recognized as a Gemini reasoning model")
	}
	if !IsGeminiReasoningModel("gemini-4-argon") {
		t.Fatal("expected gemini-4-argon to be recognized as a Gemini reasoning model")
	}
	if !IsGeminiReasoningModel("gemini-4-argon-high") {
		t.Fatal("expected gemini-4-argon-high to be recognized as a Gemini reasoning model")
	}
	if IsGeminiReasoningModel("gemini-2.5-flash") {
		t.Fatal("did not expect gemini-2.5-flash to be recognized as a Gemini reasoning model")
	}
}
