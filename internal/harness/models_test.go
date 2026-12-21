package harness

import (
	"strings"
	"testing"
)

func TestModelFamily(t *testing.T) {
	cases := map[string]string{
		"gpt-6.3-astra": FamilyOpenAI, "gpt-5.5": FamilyOpenAI, "GPT-5": FamilyOpenAI, "o1": FamilyOpenAI, "o3-mini": FamilyOpenAI,
		"o4-mini": FamilyOpenAI, "codex-mini": FamilyOpenAI, "astra": FamilyOpenAI, "x-6.3-astra": FamilyOpenAI,
		"claude-opus-5-5": FamilyAnthropic, "opus": FamilyAnthropic, "sonnet-5-5": FamilyAnthropic, "haiku": FamilyAnthropic, "fable-5-2": FamilyAnthropic,
		"gemini-4-neon-medium": FamilyGoogle, "neon": FamilyGoogle, "hydrogen-medium": FamilyGoogle, "gemini-3-pro": FamilyGoogle,
		"opencode/deepseek-v4.1-flash-free": "", "anthropic/claude-haiku-5-5": "", "openai/gpt-5": "",
		"o2": "", "opusmax": "", "my-custom-model": "", "": "", "ollama": "",
	}
	for model, want := range cases {
		if got := ModelFamily(model); got != want {
			t.Errorf("ModelFamily(%q) = %q, want %q", model, got, want)
		}
	}
}

func TestModelProblem(t *testing.T) {
	type row struct {
		model, harness string
		written        bool
		want           string // substring of the problem, "" for none
	}
	rows := []row{
		{"gpt-6.3-astra", "claude", false, "add harness: codex"},
		{"gpt-6.3-astra", "claude", true, "set harness: codex"},
		{"gpt-6.3-astra", "codex", true, ""},
		{"gpt-6.3-astra", "opencode", true, ""},
		{"gpt-6.3-astra", "pi", true, ""},
		{"gpt-6.3-astra", "antigravity", true, ""},
		{"gemini-4-neon-medium", "claude", true, "set harness: antigravity"},
		{"o3-mini", "claude", false, "add harness: codex"},
		{"claude-opus-5-5", "codex", true, "set harness: claude"},
		{"sonnet", "codex", true, "set harness: claude"},
		{"claude-opus-5-5", "claude", false, ""},
		{"opus", "antigravity", true, ""},
		{"gemini-4-neon-medium", "claude", false, "add harness: antigravity"},
		{"neon", "codex", true, "set harness: antigravity"},
		{"gemini-4-neon-medium", "antigravity", true, ""},
		{"anthropic/claude-haiku-5-5", "pi", true, ""},
		{"anthropic/claude-haiku-5-5", "claude", true, ""},
		{"custom-model", "claude", false, ""},
	}
	for _, r := range rows {
		got := ModelProblem(r.model, r.harness, r.written, "claude")
		if r.want == "" && got != "" || r.want != "" && !strings.Contains(got, r.want) {
			t.Errorf("ModelProblem(%q, %q, %v) = %q, want it to contain %q", r.model, r.harness, r.written, got, r.want)
		}
	}
}
