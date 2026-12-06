package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/upex-galaxy/jitso/internal/dispatchprefs"
)

func TestDispatchPrefsLifecycle(t *testing.T) {
	home := t.TempDir()
	agentsDir := filepath.Join(home, ".agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	agentsMD := filepath.Join(agentsDir, "AGENTS.md")
	if err := os.WriteFile(agentsMD, []byte("# Global\n\n@RTK.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runHome := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errOut strings.Builder
		code := Run(args, System{
			Stdout:    &out,
			Stderr:    &errOut,
			LookupEnv: envMap(map[string]string{"HOME": home}),
			Getwd:     func() (string, error) { return home, nil },
		})
		return code, out.String(), errOut.String()
	}

	// 1. init without --yes in non-TTY refuses (shows preview, writes nothing).
	code, out, errOut := runHome("dispatch-prefs", "init")
	if code != 2 || !strings.Contains(errOut, "--yes") || !strings.Contains(out, "dispatch-preferences.yaml") {
		t.Fatalf("init without --yes: code=%d out=%q err=%q", code, out, errOut)
	}
	if _, err := os.Stat(dispatchprefs.GlobalPath(home)); !os.IsNotExist(err) {
		t.Fatalf("init without --yes should not write file")
	}

	// 2. init --yes creates ~/.jitso/dispatch-preferences.yaml.
	code, out, errOut = runHome("dispatch-prefs", "init", "--yes")
	if code != 0 {
		t.Fatalf("init --yes failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if _, err := os.Stat(dispatchprefs.GlobalPath(home)); err != nil {
		t.Fatalf("expected global prefs file: %v", err)
	}

	// 3. set accepts unrecognized models with a stderr warning, rejects bad syntax/harness, and updates conductor.
	code, out, errOut = runHome("dispatch-prefs", "set", "conductor", "--harness", "antigravity", "--model", "nope-9000")
	if code != 0 || !strings.Contains(out, "conductor -> antigravity / nope-9000") || !strings.Contains(errOut, "jitso: warning:") || !strings.Contains(errOut, "agy models") {
		t.Fatalf("set unrecognized model should warn and succeed: code=%d out=%q err=%q", code, out, errOut)
	}
	code, _, errOut = runHome("dispatch-prefs", "set", "conductor", "--harness", "antigravity", "--model", "bad model")
	if code != 2 || !strings.Contains(errOut, "without spaces or control characters") {
		t.Fatalf("set model with space should reject: code=%d err=%q", code, errOut)
	}
	code, _, errOut = runHome("dispatch-prefs", "set", "conductor", "--harness", "unknown-harness", "--model", "gemini-2.5-pro")
	if code != 2 || !strings.Contains(errOut, "unknown harness") {
		t.Fatalf("set unknown harness should reject: code=%d err=%q", code, errOut)
	}
	code, out, errOut = runHome("dispatch-prefs", "set", "conductor", "--harness", "antigravity", "--model", "gemini-2.5-pro", "--effort", "high")
	if code != 0 || !strings.Contains(out, "conductor -> antigravity / gemini-2.5-pro") || errOut != "" {
		t.Fatalf("set known model failed or warned: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. show --json returns updated effective preferences.
	code, out, errOut = runHome("dispatch-prefs", "show", "--json")
	if code != 0 {
		t.Fatalf("show --json failed: code=%d err=%q", code, errOut)
	}
	var payload struct {
		Tiers []dispatchprefs.ResolvedEntry `json:"tiers"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("show --json invalid JSON: %v\n%s", err, out)
	}
	if len(payload.Tiers) != 5 || payload.Tiers[0].Harness != "antigravity" || payload.Tiers[0].Model != "gemini-2.5-pro" {
		t.Fatalf("unexpected tiers: %+v", payload.Tiers)
	}

	// 5. sync without --yes refuses and writes nothing.
	code, out, errOut = runHome("dispatch-prefs", "sync")
	if code != 2 || !strings.Contains(out, "DISPATCH-PREFERENCES.md") || !strings.Contains(out, "AGENTS.md") {
		t.Fatalf("sync without --yes: code=%d out=%q err=%q", code, out, errOut)
	}

	// 6. sync --yes writes ~/.agents/DISPATCH-PREFERENCES.md and appends @DISPATCH-PREFERENCES.md.
	code, out, errOut = runHome("dispatch-prefs", "sync", "--yes")
	if code != 0 {
		t.Fatalf("sync --yes failed: code=%d out=%q err=%q", code, out, errOut)
	}
	summaryBytes, err := os.ReadFile(dispatchprefs.SummaryPath(home))
	if err != nil {
		t.Fatalf("summary not written: %v", err)
	}
	if !strings.Contains(string(summaryBytes), "# Agent dispatch preferences") || !strings.Contains(string(summaryBytes), "antigravity / gemini-2.5-pro") {
		t.Errorf("unexpected summary:\n%s", summaryBytes)
	}
	agentsBytes, err := os.ReadFile(agentsMD)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agentsBytes), "@DISPATCH-PREFERENCES.md") {
		t.Errorf("AGENTS.md missing import:\n%s", agentsBytes)
	}

	// 7. sync --yes again is idempotent (nothing to do).
	code, out, errOut = runHome("dispatch-prefs", "sync", "--yes")
	if code != 0 || !strings.Contains(out, "nothing to do") {
		t.Fatalf("second sync not idempotent: code=%d out=%q err=%q", code, out, errOut)
	}

	// 8. sync --remove --yes reverts both files cleanly.
	code, out, errOut = runHome("dispatch-prefs", "sync", "--remove", "--yes")
	if code != 0 {
		t.Fatalf("sync --remove --yes failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if _, err := os.Stat(dispatchprefs.SummaryPath(home)); !os.IsNotExist(err) {
		t.Errorf("summary should be deleted on --remove")
	}
	reverted, _ := os.ReadFile(agentsMD)
	if string(reverted) != "# Global\n\n@RTK.md\n" {
		t.Errorf("AGENTS.md not reverted cleanly:\n%q", string(reverted))
	}
}

func envMap(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}
