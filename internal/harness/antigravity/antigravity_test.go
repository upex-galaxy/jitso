package antigravity

import (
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
	if len(spec.Files) != 3 {
		t.Fatalf("Files len = %d, want 3 (plugin.json, mcp_config.json, hooks.json)", len(spec.Files))
	}
	if spec.Files[0].Name != PluginManifestFile || spec.Files[1].Name != PluginMCPFile || spec.Files[2].Name != HooksFile {
		t.Errorf("File names = %q, %q, %q", spec.Files[0].Name, spec.Files[1].Name, spec.Files[2].Name)
	}
	if strings.Contains(string(spec.Files[1].Data), "SECRET") || strings.Contains(string(spec.Files[1].Data), "nope") {
		t.Errorf("mcp_config.json leaked env: %s", spec.Files[1].Data)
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
