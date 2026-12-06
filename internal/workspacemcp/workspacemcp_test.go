package workspacemcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/upex-galaxy/jitso/internal/harness"
)

func TestInstallAndCleanupFreshFile(t *testing.T) {
	checkout := t.TempDir()
	stateDir := filepath.Join(checkout, ".jitso")
	launchID := "L20261206T200000-abcd"
	launchDir := filepath.Join(stateDir, "launches", launchID)
	if err := os.MkdirAll(launchDir, 0o755); err != nil {
		t.Fatal(err)
	}

	servers := harness.MCPConfig{
		Servers: []harness.MCPServer{
			{Name: "j_dbhub", Command: "/bin/dbhub", Args: []string{"--stdio"}},
		},
	}
	if err := Install(checkout, ".agents/mcp_config.json", launchDir, servers); err != nil {
		t.Fatalf("Install: %v", err)
	}

	target := filepath.Join(checkout, ".agents", "mcp_config.json")
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if !strings.Contains(string(raw), `"j_dbhub"`) {
		t.Fatalf("target missing j_dbhub: %s", raw)
	}

	if err := Cleanup(stateDir, launchID); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("target still exists after Cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(checkout, ".agents")); !os.IsNotExist(err) {
		t.Errorf(".agents dir still exists after Cleanup: %v", err)
	}
	// Second Cleanup is a no-op.
	if err := Cleanup(stateDir, launchID); err != nil {
		t.Fatalf("second Cleanup: %v", err)
	}
}

func TestInstallMergesAndCleanupPreservesOwnerEntries(t *testing.T) {
	checkout := t.TempDir()
	stateDir := filepath.Join(checkout, ".jitso")
	launchID := "L20261206T200001-beef"
	launchDir := filepath.Join(stateDir, "launches", launchID)
	if err := os.MkdirAll(launchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(checkout, ".agents", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{"extra":true,"mcpServers":{"owner":{"command":"/usr/bin/owner","args":["-v"]}}}`
	if err := os.WriteFile(target, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	servers := harness.MCPConfig{
		Servers: []harness.MCPServer{
			{Name: "j_probe", Command: "python3", Args: []string{"/abs/probe.py"}},
		},
	}
	if err := Install(checkout, ".agents/mcp_config.json", launchDir, servers); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := Cleanup(stateDir, launchID); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}

	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target after Cleanup: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc["extra"] != true {
		t.Errorf("lost top-level key extra: %v", doc)
	}
	mcpMap := doc["mcpServers"].(map[string]any)
	if _, ok := mcpMap["owner"]; !ok {
		t.Errorf("lost owner server: %v", mcpMap)
	}
	if _, ok := mcpMap["j_probe"]; ok {
		t.Errorf("j_probe was not removed: %v", mcpMap)
	}
}

func TestInstallRejectsCollisionAndInvalidJSON(t *testing.T) {
	t.Run("collision", func(t *testing.T) {
		checkout := t.TempDir()
		launchDir := t.TempDir()
		target := filepath.Join(checkout, ".agents", "mcp_config.json")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		orig := `{"mcpServers":{"j_dbhub":{"command":"/keep"}}}`
		if err := os.WriteFile(target, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		err := Install(checkout, ".agents/mcp_config.json", launchDir, harness.MCPConfig{
			Servers: []harness.MCPServer{{Name: "j_dbhub", Command: "/new"}},
		})
		if err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("err = %v, want already exists", err)
		}
		got, _ := os.ReadFile(target)
		if string(got) != orig {
			t.Errorf("file modified on collision: %s", got)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		checkout := t.TempDir()
		launchDir := t.TempDir()
		target := filepath.Join(checkout, ".agents", "mcp_config.json")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		orig := "{broken"
		if err := os.WriteFile(target, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		err := Install(checkout, ".agents/mcp_config.json", launchDir, harness.MCPConfig{
			Servers: []harness.MCPServer{{Name: "j_dbhub", Command: "/new"}},
		})
		if err == nil || !strings.Contains(err.Error(), "valid JSON") {
			t.Fatalf("err = %v, want valid JSON error", err)
		}
		got, _ := os.ReadFile(target)
		if string(got) != orig {
			t.Errorf("file modified on invalid JSON: %s", got)
		}
	})
}
