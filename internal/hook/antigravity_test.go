package hook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func agyPayload(name string, args map[string]any) map[string]any {
	return map[string]any{
		"hookEventName": "PreToolUse",
		"toolCall": map[string]any{
			"id":   "toolu_1",
			"name": name,
			"args": args,
		},
	}
}

func TestGuardAntigravityFiveEvasionFamiliesAndFalsePositives(t *testing.T) {
	l := Launcher{}
	cases := []struct {
		name string
		in   map[string]any
		want string
	}{
		// 5 evasion families
		{"1-quotes", agyPayload("run_command", map[string]any{"CommandLine": `"agy" --model gemini-4-neon-medium`}), "agy"},
		{"1-quotes-orca", agyPayload("run_command", map[string]any{"CommandLine": `orca "orchestration" worker-start --run r1`}), "orchestration worker-start"},
		{"2-chained-semi", agyPayload("run_command", map[string]any{"CommandLine": `ls; agy -i hi`}), "agy"},
		{"2-chained-and", agyPayload("run_command", map[string]any{"CommandLine": `echo ok && orca orchestration worker-start --run r1`}), "orchestration worker-start"},
		{"3-subshell", agyPayload("run_command", map[string]any{"CommandLine": `(agy -p hi)`}), "agy"},
		{"3-cmd-subst", agyPayload("run_command", map[string]any{"CommandLine": `echo $(agy -p hi)`}), "agy"},
		{"3-backticks", agyPayload("run_command", map[string]any{"CommandLine": "echo `agy -p hi`"}), "agy"},
		{"4-interpreter", agyPayload("run_command", map[string]any{"CommandLine": `bash -c "agy -i hi"`}), "agy"},
		{"5-env-and-path", agyPayload("run_command", map[string]any{"CommandLine": `env X=1 /usr/local/bin/agy -i hi`}), "agy"},
		{"5-windows-path", agyPayload("run_command", map[string]any{"CommandLine": `'C:\Users\ely\.local\bin\agy.exe' -i hi`}), "agy"},
		// MCP tool in Antigravity camelCase
		{"mcp-start-worker", agyPayload("mcp__orca__start_worker", map[string]any{"spec": "do it"}), "orca-bridge start_worker"},
		{"mcp-create-terminal-antigravity", agyPayload("mcp__orca__create_terminal", map[string]any{"agent": "antigravity"}), "orca-bridge create_terminal with a harness"},
		// False positives (must pass silently)
		{"fp-echo", agyPayload("run_command", map[string]any{"CommandLine": `echo "never run agy or git push here"`}), ""},
		{"fp-grep", agyPayload("run_command", map[string]any{"CommandLine": `grep "agy" notes.md`}), ""},
		{"fp-agy-models", agyPayload("run_command", map[string]any{"CommandLine": `agy models`}), ""},
		{"fp-agy-plugin-list", agyPayload("run_command", map[string]any{"CommandLine": `agy plugin list`}), ""},
		{"fp-agy-help", agyPayload("run_command", map[string]any{"CommandLine": `agy --help`}), ""},
		{"fp-other-tool", agyPayload("read_file", map[string]any{"Path": "/tmp/a"}), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := l.GuardVerb(tc.in)
			if got != tc.want {
				t.Errorf("GuardVerb = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRunGuardAntigravityOutputsTopLevelAllowJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "jitso"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jitso", "jitso.yaml"), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(agyPayload("run_command", map[string]any{"CommandLine": "agy -i hi"}))
	var out bytes.Buffer
	RunGuard(Deps{
		Stdin:  bytes.NewReader(raw),
		Stdout: &out,
		Getenv: func(k string) string {
			if k == "CLAUDE_PROJECT_DIR" {
				return dir
			}
			return ""
		},
	})
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %q (%v)", out.String(), err)
	}
	if got["decision"] != Allow {
		t.Errorf("decision = %v, want %q", got["decision"], Allow)
	}
	reason, _ := got["reason"].(string)
	if !strings.Contains(reason, "JITSO advisory:") || !strings.Contains(reason, "(advisory: agy)") {
		t.Errorf("reason = %q, want JITSO advisory for agy", reason)
	}
}
