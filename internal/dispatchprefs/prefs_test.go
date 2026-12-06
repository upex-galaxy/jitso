package dispatchprefs

import (
	"strings"
	"testing"
)

func TestParseAndMarshalRoundTrip(t *testing.T) {
	def := Default()
	raw, err := Marshal(def)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	parsed, warns, err := Parse(raw, nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(warns) != 0 {
		t.Errorf("unexpected warnings for defaults: %v", warns)
	}
	if parsed.Version != SchemaVersion {
		t.Errorf("version = %d, want %d", parsed.Version, SchemaVersion)
	}
	if len(parsed.Tiers) != len(Tiers) {
		t.Fatalf("got %d tiers, want %d", len(parsed.Tiers), len(Tiers))
	}
	for _, tier := range Tiers {
		if parsed.Tiers[tier] != def.Tiers[tier] {
			t.Errorf("tier %s = %+v, want %+v", tier, parsed.Tiers[tier], def.Tiers[tier])
		}
	}
}

func TestParseValidationErrors(t *testing.T) {
	tests := []struct {
		name     string
		yaml     string
		extra    []string
		wantErr  string
		wantWarn string
	}{
		{"empty", "  \n", nil, "empty", ""},
		{"not mapping", "- a\n- b\n", nil, "mapping", ""},
		{"unknown top key", "version: 1\nextra: true\ntiers:\n  worker:\n    harness: claude\n    model: claude-sonnet-4\n", nil, `unknown top-level key "extra"`, ""},
		{"unsupported version", "version: 2\ntiers:\n  worker:\n    harness: claude\n    model: claude-sonnet-4\n", nil, "unsupported version 2", ""},
		{"no tiers", "version: 1\ntiers: {}\n", nil, "at least one tier", ""},
		{"unknown tier", "version: 1\ntiers:\n  boss:\n    harness: claude\n    model: claude-sonnet-4\n", nil, `unknown tier "boss"`, ""},
		{"unknown harness", "version: 1\ntiers:\n  worker:\n    harness: cursor\n    model: gpt-5\n", nil, `unknown harness "cursor"`, ""},
		{"unknown model for claude warns", "version: 1\ntiers:\n  worker:\n    harness: claude\n    model: gpt-5.4\n", nil, "", `model "gpt-5.4" is not recognized for harness "claude"`},
		{"unknown model for antigravity warns", "version: 1\ntiers:\n  conductor:\n    harness: antigravity\n    model: mystery-9000\n", nil, "", `agy models`},
		{"unknown model for codex warns", "version: 1\ntiers:\n  worker:\n    harness: codex\n    model: gpt-6-luna\n", nil, "", `codex debug models`},
		{"model with spaces rejected", "version: 1\ntiers:\n  worker:\n    harness: codex\n    model: \"gpt 6\"\n", nil, "without spaces or control characters", ""},
		{"model with control char rejected", "version: 1\ntiers:\n  worker:\n    harness: codex\n    model: \"gpt-6\\tbad\"\n", nil, "without spaces or control characters", ""},
		{"invalid effort", "version: 1\ntiers:\n  worker:\n    harness: claude\n    model: claude-sonnet-4\n    effort: turbo\n", nil, `unknown effort "turbo"`, ""},
		{"missing model", "version: 1\ntiers:\n  worker:\n    harness: claude\n", nil, "tiers.worker.model is required", ""},
		{"missing harness", "version: 1\ntiers:\n  worker:\n    model: claude-sonnet-4\n", nil, "tiers.worker.harness is required", ""},
		{"unknown entry key", "version: 1\ntiers:\n  worker:\n    harness: claude\n    model: claude-sonnet-4\n    bogus: 1\n", nil, "invalid schema", ""},
		{"duplicate tier", "version: 1\ntiers:\n  worker:\n    harness: claude\n    model: claude-sonnet-4\n  worker:\n    harness: codex\n    model: gpt-5.4\n", nil, `duplicate tier "worker"`, ""},
		{"extra configured model passes silently", "version: 1\ntiers:\n  worker:\n    harness: antigravity\n    model: custom-local-1\n", []string{"custom-local-1"}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, warns, err := Parse([]byte(tt.yaml), tt.extra)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("err = %v, want substring %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			joined := strings.Join(warns, "\n")
			if tt.wantWarn == "" {
				if len(warns) != 0 {
					t.Errorf("got warnings %v, want none", warns)
				}
				return
			}
			if !strings.Contains(joined, tt.wantWarn) {
				t.Errorf("warnings = %q, want substring %q", joined, tt.wantWarn)
			}
		})
	}
}

func TestValidateModelAllHarnesses(t *testing.T) {
	known := []struct{ h, m string }{
		{"claude", "claude-opus-4-6"},
		{"claude", "sonnet"},
		{"codex", "gpt-5.4"},
		{"codex", "o3"},
		{"antigravity", "gemini-2.5-pro"},
		{"antigravity", "claude-sonnet-4-6"},
		{"opencode", "anthropic/claude-sonnet-4-6"},
		{"opencode", "gpt-5.4"},
		{"pi", "google/gemini-2.5-pro"},
	}
	for _, tc := range known {
		warn, err := ValidateModel(tc.h, tc.m, nil)
		if err != nil {
			t.Errorf("ValidateModel(%q, %q) failed: %v", tc.h, tc.m, err)
		}
		if warn != "" {
			t.Errorf("ValidateModel(%q, %q) warned %q, want none", tc.h, tc.m, warn)
		}
	}
	softWarn := []struct{ h, m, wantHint string }{
		{"claude", "fable", "Claude accepts aliases and full model IDs"},
		{"claude", "gemini-2.5-pro", "Claude accepts aliases and full model IDs"},
		{"codex", "gpt-6-luna", "codex debug models"},
		{"codex", "claude-opus-4-6", "codex debug models"},
		{"antigravity", "llama-3", "agy models"},
		{"opencode", "no-slash-unknown", "opencode models"},
		{"pi", "custom-model", `"pi"`},
	}
	for _, tc := range softWarn {
		warn, err := ValidateModel(tc.h, tc.m, nil)
		if err != nil {
			t.Errorf("ValidateModel(%q, %q) returned error %v, want soft warning", tc.h, tc.m, err)
		}
		if !strings.Contains(warn, tc.h) || !strings.Contains(warn, tc.m) || !strings.Contains(warn, tc.wantHint) {
			t.Errorf("ValidateModel(%q, %q) warn = %q, want harness, model and %q", tc.h, tc.m, warn, tc.wantHint)
		}
	}
	rejected := []struct{ h, m string }{
		{"claude", "claude-opus-4 6"},
		{"claude", "claude\nopus"},
		{"claude", "claude\x00opus"},
		{"claude", ""},
		{"unknown-harness", "gpt-5.4"},
	}
	for _, tc := range rejected {
		if _, err := ValidateModel(tc.h, tc.m, nil); err == nil {
			t.Errorf("ValidateModel(%q, %q) succeeded, want error", tc.h, tc.m)
		}
	}
}

func TestMergePrecedence(t *testing.T) {
	global := Default()
	project := File{
		Version: 1,
		Tiers: map[string]Entry{
			"conductor": {Harness: "antigravity", Model: "gemini-2.5-pro", Effort: "high"},
		},
	}
	got := Merge(&global, &project)
	if len(got) != 5 {
		t.Fatalf("len = %d, want 5", len(got))
	}
	if got[0].Tier != "conductor" || got[0].Harness != "antigravity" || got[0].Source != "project" {
		t.Errorf("conductor = %+v, want project override", got[0])
	}
	if got[1].Tier != "operator" || got[1].Source != "global" {
		t.Errorf("operator = %+v, want global fallback", got[1])
	}
}
