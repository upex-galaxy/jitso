package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/upex-galaxy/jitso/internal/harness"
)

func TestSpecDirectWithMCPAndGuard(t *testing.T) {
	in := harness.SpecInput{
		Model:         "gemini-4-neon-medium",
		Effort:        "medium",
		LaunchDir:     "/l",
		Checkout:      "/repo",
		MCPNames:      []string{"dbhub"},
		RepoServers:   map[string]any{"dbhub": map[string]any{"command": "dbhub", "args": []any{"--stdio"}, "env": map[string]any{"SECRET": "nope"}}},
		GuardCommand:  "jitso hook guard",
		InitialPrompt: "Read /l/brief.md",
	}
	spec, err := (Adapter{}).Spec(in)
	if err != nil {
		t.Fatalf("Spec: %v", err)
	}
	wantArgv := []string{
		"agy", "--dangerously-skip-permissions",
		"--add-dir", filepath.Join("/l", ConfigDir),
		"--model", "gemini-4-neon-medium",
		"--effort", "medium",
		"-i", "Read /l/brief.md",
	}
	if !reflect.DeepEqual(spec.Argv, wantArgv) {
		t.Errorf("Argv = %q, want %q", spec.Argv, wantArgv)
	}
	if spec.Cwd != "/repo" {
		t.Errorf("Cwd = %q, want /repo", spec.Cwd)
	}
	if len(spec.Files) != 1 || spec.Files[0].Name != HooksFile {
		t.Fatalf("Files = %+v, want only %q", spec.Files, HooksFile)
	}
	if spec.WorkspaceMCP == nil || spec.WorkspaceMCP.RelPath != WorkspaceMCPFile {
		t.Fatalf("WorkspaceMCP = %+v, want RelPath %q", spec.WorkspaceMCP, WorkspaceMCPFile)
	}
	if len(spec.WorkspaceMCP.Servers.Servers) != 1 || spec.WorkspaceMCP.Servers.Servers[0].Name != "j_dbhub" {
		t.Fatalf("WorkspaceMCP.Servers = %+v, want j_dbhub", spec.WorkspaceMCP.Servers.Servers)
	}
	raw, err := json.Marshal(spec.WorkspaceMCP.Servers)
	if err != nil {
		t.Fatalf("marshal WorkspaceMCP: %v", err)
	}
	if strings.Contains(string(raw), "SECRET") || strings.Contains(string(raw), "nope") {
		t.Errorf("workspace mcp leaked env: %s", raw)
	}
}

func TestSpecRejectsOverlongServerName(t *testing.T) {
	longName := strings.Repeat("a", 62)
	_, err := (Adapter{}).Spec(harness.SpecInput{
		Model:       "gemini-4-neon-medium",
		LaunchDir:   "/l",
		MCPNames:    []string{longName},
		RepoServers: map[string]any{longName: map[string]any{"command": "x"}},
	})
	if err == nil || !strings.Contains(err.Error(), "64-character") {
		t.Fatalf("err = %v, want 64-character limit error", err)
	}
}

func TestSpecFleetWithPackageAndCrossRepo(t *testing.T) {
	spec, err := (Adapter{}).Spec(harness.SpecInput{
		Model:           "gemini-4-neon-high",
		Effort:          "high",
		LaunchDir:       "/l",
		PackageDir:      "/l/pkg",
		LaunchDirAccess: true,
	})
	if err != nil {
		t.Fatalf("Spec: %v", err)
	}
	wantArgv := []string{
		"agy", "--dangerously-skip-permissions",
		"--add-dir", "/l/pkg",
		"--add-dir", "/l",
		"--model", "gemini-4-neon-high",
		"--effort", "high",
	}
	if !reflect.DeepEqual(spec.Argv, wantArgv) {
		t.Errorf("Argv = %q, want %q", spec.Argv, wantArgv)
	}
	if len(spec.Files) != 0 {
		t.Errorf("Files = %d, want 0", len(spec.Files))
	}
}

func TestSpecResolvesRelativeMCPPaths(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "probe_mcp.py")
	if err := os.WriteFile(script, []byte("# probe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := (Adapter{}).Spec(harness.SpecInput{
		Model:     "gemini-4-neon-medium",
		Effort:    "medium",
		LaunchDir: filepath.Join(root, ".jitso", "launches", "L1"),
		RepoRoot:  root,
		MCPNames:  []string{"probe", "localbin"},
		RepoServers: map[string]any{
			"probe": map[string]any{
				"command": "python3",
				"args": []any{
					"probe_mcp.py",
					"--config=./data/cfg.json",
					"--file=probe_mcp.py",
					"--transport",
					"stdio",
					"@scope/pkg",
					"https://example.invalid/mcp",
				},
			},
			"localbin": map[string]any{
				"command": "./scripts/mcp.sh",
				"args":    []any{"./probe_mcp.py", "../shared/tool.py", "/abs/file.json"},
			},
		},
	})
	if err != nil {
		t.Fatalf("Spec: %v", err)
	}
	if spec.WorkspaceMCP == nil {
		t.Fatalf("WorkspaceMCP = nil, want non-nil")
	}
	raw, err := json.Marshal(spec.WorkspaceMCP.Servers)
	if err != nil {
		t.Fatalf("marshal WorkspaceMCP: %v", err)
	}
	var parsed struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal workspace mcp: %v", err)
	}
	probe := parsed.MCPServers["j_probe"]
	if probe.Command != "python3" {
		t.Errorf("j_probe.command = %q, want python3", probe.Command)
	}
	wantProbeArgs := []string{
		filepath.Join(root, "probe_mcp.py"),
		"--config=" + filepath.Join(root, "data", "cfg.json"),
		"--file=" + filepath.Join(root, "probe_mcp.py"),
		"--transport",
		"stdio",
		"@scope/pkg",
		"https://example.invalid/mcp",
	}
	if !reflect.DeepEqual(probe.Args, wantProbeArgs) {
		t.Errorf("j_probe.args = %q, want %q", probe.Args, wantProbeArgs)
	}
	localbin := parsed.MCPServers["j_localbin"]
	wantCmd := filepath.Join(root, "scripts", "mcp.sh")
	if localbin.Command != wantCmd {
		t.Errorf("localbin.command = %q, want %q", localbin.Command, wantCmd)
	}
	wantLocalArgs := []string{
		filepath.Join(root, "probe_mcp.py"),
		filepath.Join(root, "..", "shared", "tool.py"),
		"/abs/file.json",
	}
	if !reflect.DeepEqual(localbin.Args, wantLocalArgs) {
		t.Errorf("localbin.args = %q, want %q", localbin.Args, wantLocalArgs)
	}
}

func TestTrustDialog(t *testing.T) {
	d := (Adapter{}).TrustDialog()
	screen := "Accessing workspace:\n/repo\nDo you trust the contents of this project?\nAntigravity CLI requires permission to read, edit, and execute files here.\n> Yes, I trust this folder\n  No, exit\n↑/↓ Navigate · enter Confirm"
	if !d.Detect(screen) {
		t.Errorf("Detect(agy trust screen) = false, want true")
	}
	for _, non := range []string{
		"",
		"❯ \n Gemini 4 Neon · medium",
		"Do you trust the contents of this project?",
		"> Yes, I trust this folder",
		"Trust this folder?\n1. Trust and continue",
	} {
		if d.Detect(non) {
			t.Errorf("Detect(%q) = true, want false", non)
		}
	}
	if !reflect.DeepEqual(d.ConfirmKeys, []string{"\r"}) {
		t.Errorf("ConfirmKeys = %q, want %q", d.ConfirmKeys, []string{"\r"})
	}
}
