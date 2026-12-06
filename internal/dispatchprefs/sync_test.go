package dispatchprefs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRenderSummaryCompactAndTitled(t *testing.T) {
	out := RenderSummary(Default())
	if !strings.HasPrefix(out, "# Agent dispatch preferences\n") {
		t.Errorf("missing title in:\n%s", out)
	}
	for _, want := range []string{
		"explicit user request > project",
		"never override an explicit user instruction",
		"- conductor: claude / claude-opus-4-6 (effort: high)",
		"jitso dispatch-prefs set",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("summary lacks %q:\n%s", want, out)
		}
	}
	// Target ~120 tokens (~90 words); guard against accidental bloat.
	words := len(strings.Fields(out))
	if words > 110 {
		t.Errorf("summary has %d words, want compact (~80 words / ~120 tokens):\n%s", words, out)
	}
}

func TestAddAndRemoveImport(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		added string
	}{
		{
			"appends to LF file with trailing newline",
			"# Rules\n\n@RTK.md\n",
			"# Rules\n\n@RTK.md\n\n@DISPATCH-PREFERENCES.md\n",
		},
		{
			"preserves CRLF on Windows files",
			"# Rules\r\n\r\n@RTK.md\r\n",
			"# Rules\r\n\r\n@RTK.md\r\n\r\n@DISPATCH-PREFERENCES.md\r\n",
		},
		{
			"handles file without trailing newline",
			"# Rules",
			"# Rules\n\n@DISPATCH-PREFERENCES.md\n",
		},
		{
			"ignores import inside fenced code block",
			"```md\n@DISPATCH-PREFERENCES.md\n```\n",
			"```md\n@DISPATCH-PREFERENCES.md\n```\n\n@DISPATCH-PREFERENCES.md\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next, changed := AddImport([]byte(tt.in))
			if !changed {
				t.Fatalf("expected changed=true")
			}
			if string(next) != tt.added {
				t.Fatalf("AddImport:\ngot  %q\nwant %q", string(next), tt.added)
			}
			// Idempotent on second call.
			again, changed2 := AddImport(next)
			if changed2 || string(again) != string(next) {
				t.Fatalf("AddImport not idempotent: changed=%v, got %q", changed2, string(again))
			}
			// Reversible with RemoveImport.
			restored, removed := RemoveImport(next)
			if !removed {
				t.Fatalf("RemoveImport expected changed=true")
			}
			wantRestored := tt.in
			if !strings.HasSuffix(wantRestored, "\n") {
				wantRestored += "\n"
			}
			if string(restored) != wantRestored {
				t.Fatalf("RemoveImport:\ngot  %q\nwant %q", string(restored), wantRestored)
			}
		})
	}
}

func TestGlobalInstructionTargetsDeduplicatesSymlinks(t *testing.T) {
	home := t.TempDir()
	agentsDir := filepath.Join(home, ".agents")
	claudeDir := filepath.Join(home, ".claude")
	codexDir := filepath.Join(home, ".codex")
	for _, d := range []string{agentsDir, claudeDir, codexDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	agentsFile := filepath.Join(agentsDir, "AGENTS.md")
	if err := os.WriteFile(agentsFile, []byte("# Global\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(agentsFile, filepath.Join(claudeDir, "CLAUDE.md")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(agentsFile, filepath.Join(codexDir, "AGENTS.md")); err != nil {
			t.Fatal(err)
		}
		targets, notes, err := GlobalInstructionTargets(home, "")
		if err != nil {
			t.Fatalf("GlobalInstructionTargets: %v", err)
		}
		if len(targets) != 1 {
			t.Fatalf("got %d targets, want 1 deduplicated target: %+v", len(targets), targets)
		}
		if targets[0].Display != "~/.agents/AGENTS.md" {
			t.Errorf("display = %q, want ~/.agents/AGENTS.md", targets[0].Display)
		}
		if len(notes) != 2 {
			t.Errorf("got %d dedup notes, want 2: %v", len(notes), notes)
		}
	}
}
