// Package workspacemcp merges per-launch project MCP servers into a
// harness-scoped workspace file (such as <checkout>/.agents/mcp_config.json
// for Antigravity) without overwriting existing owner entries, records the
// added keys in the launch folder, and removes only those keys on launch
// rollback, close or reap.
package workspacemcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/upex-galaxy/jitso/internal/harness"
	"github.com/upex-galaxy/jitso/internal/project"
)

// ManifestFile is the tracking file written inside .jitso/launches/<id>/.
const ManifestFile = "workspace-mcp.json"

const (
	lockTimeout = 5 * time.Second
	lockStale   = 30 * time.Second
	lockPoll    = 10 * time.Millisecond
)

type manifest struct {
	Path        string   `json:"path"`
	Servers     []string `json:"servers"`
	CreatedFile bool     `json:"created_file"`
	CreatedDir  bool     `json:"created_dir"`
}

// Install merges servers into <checkout>/<relPath> and records the added server
// names in <launchDir>/workspace-mcp.json. Existing top-level keys and existing
// mcpServers entries are preserved. If the existing file is unreadable, invalid
// JSON, not an object, has a non-object mcpServers value, or already contains
// any server name from servers, Install returns an error without modifying the
// file.
func Install(checkout, relPath, launchDir string, servers harness.MCPConfig) error {
	if len(servers.Servers) == 0 {
		return nil
	}
	if checkout == "" || relPath == "" {
		return fmt.Errorf("cannot write %s: missing checkout directory", relPath)
	}
	targetPath := filepath.Join(checkout, filepath.FromSlash(relPath))
	targetDir := filepath.Dir(targetPath)

	createdDir := false
	if info, err := os.Stat(targetDir); errors.Is(err, fs.ErrNotExist) {
		createdDir = true
	} else if err != nil {
		return fmt.Errorf("cannot inspect %s: %w", targetDir, err)
	} else if !info.IsDir() {
		return fmt.Errorf("cannot write %s: %s is not a directory", relPath, targetDir)
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %w", targetDir, err)
	}
	installed := false
	if createdDir {
		defer func() {
			if !installed {
				_ = os.Remove(targetDir)
			}
		}()
	}
	unlock, err := acquireLock(targetPath)
	if err != nil {
		return fmt.Errorf("cannot lock %s: %w", targetPath, err)
	}
	defer unlock()

	doc, mcpServers, createdFile, err := readTarget(targetPath, relPath)
	if err != nil {
		return err
	}
	// If another active launch already created this file in the same checkout,
	// inherit file/dir creation ownership so the last launch to close cleans up.
	launchesDir := filepath.Dir(launchDir)
	if !createdFile {
		if sibling, ok := activeOwner(launchesDir, filepath.Base(launchDir), targetPath); ok {
			createdFile = sibling.CreatedFile
			createdDir = sibling.CreatedDir
		}
	}

	added := make([]string, 0, len(servers.Servers))
	seen := make(map[string]bool, len(servers.Servers))
	for _, s := range servers.Servers {
		if _, exists := mcpServers[s.Name]; exists || seen[s.Name] {
			return fmt.Errorf("cannot write %s: MCP server %q already exists in %s (close or reap the earlier launch, or use a separate worktree)", relPath, s.Name, targetPath)
		}
		seen[s.Name] = true
		added = append(added, s.Name)
	}

	for _, s := range servers.Servers {
		args := s.Args
		if args == nil {
			args = []string{}
		}
		mcpServers[s.Name] = map[string]any{
			"command": s.Command,
			"args":    args,
		}
	}
	doc["mcpServers"] = mcpServers

	data, err := marshalDoc(doc)
	if err != nil {
		return fmt.Errorf("cannot encode %s: %w", targetPath, err)
	}
	if err := writeAtomic(targetPath, data); err != nil {
		return fmt.Errorf("cannot write %s: %w", targetPath, err)
	}

	m := manifest{
		Path:        targetPath,
		Servers:     added,
		CreatedFile: createdFile,
		CreatedDir:  createdDir,
	}
	mData, err := marshalDoc(m)
	if err != nil {
		return fmt.Errorf("cannot encode %s: %w", ManifestFile, err)
	}
	if err := os.WriteFile(filepath.Join(launchDir, ManifestFile), mData, 0o644); err != nil {
		return fmt.Errorf("cannot write %s: %w", ManifestFile, err)
	}
	installed = true
	return nil
}

// Cleanup removes only the MCP server entries recorded for launchID in
// <stateDir>/launches/<launchID>/workspace-mcp.json. If the file was created by
// this launch and no servers or other top-level keys remain, the file (and its
// parent directory when created by this launch and now empty) is removed. It is
// a no-op when no manifest exists.
func Cleanup(stateDir, launchID string) error {
	if stateDir == "" || launchID == "" {
		return nil
	}
	manifestPath := filepath.Join(stateDir, "launches", launchID, ManifestFile)
	raw, err := os.ReadFile(manifestPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", manifestPath, err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("cannot parse %s: %w", manifestPath, err)
	}
	if m.Path == "" {
		_ = os.Remove(manifestPath)
		return nil
	}

	targetDir := filepath.Dir(m.Path)
	if info, err := os.Stat(targetDir); err == nil && info.IsDir() {
		unlock, err := acquireLock(m.Path)
		if err != nil {
			return fmt.Errorf("cannot lock %s: %w", m.Path, err)
		}
		defer func() {
			unlock()
			if m.CreatedDir {
				// os.Remove succeeds only when the directory is empty.
				_ = os.Remove(targetDir)
			}
		}()
	}

	targetRaw, err := os.ReadFile(m.Path)
	if errors.Is(err, fs.ErrNotExist) {
		_ = os.Remove(manifestPath)
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", m.Path, err)
	}

	doc, mcpServers, err := parseExisting(targetRaw, m.Path)
	if err != nil {
		return err
	}
	for _, name := range m.Servers {
		delete(mcpServers, name)
	}

	otherKeys := 0
	for k := range doc {
		if k != "mcpServers" {
			otherKeys++
		}
	}

	launchesDir := filepath.Join(stateDir, "launches")
	_, siblingActive := activeOwner(launchesDir, launchID, m.Path)

	if m.CreatedFile && len(mcpServers) == 0 && otherKeys == 0 && !siblingActive {
		if err := os.Remove(m.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("cannot remove %s: %w", m.Path, err)
		}
	} else {
		doc["mcpServers"] = mcpServers
		data, err := marshalDoc(doc)
		if err != nil {
			return fmt.Errorf("cannot encode %s: %w", m.Path, err)
		}
		if err := writeAtomic(m.Path, data); err != nil {
			return fmt.Errorf("cannot write %s: %w", m.Path, err)
		}
	}
	_ = os.Remove(manifestPath)
	return nil
}

// acquireLock takes an atomic per-file directory lock (<targetPath>.jitso.lock).
func acquireLock(targetPath string) (func(), error) {
	lockDir := targetPath + ".jitso.lock"
	deadline := time.Now().Add(lockTimeout)
	for {
		err := os.Mkdir(lockDir, 0o755)
		if err == nil {
			return func() { _ = os.Remove(lockDir) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if info, statErr := os.Stat(lockDir); statErr == nil && time.Since(info.ModTime()) > lockStale {
			_ = os.Remove(lockDir)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for lock %s", lockDir)
		}
		time.Sleep(lockPoll)
	}
}

// activeOwner reports whether another launch under launchesDir (other than
// skipID) has an active workspace-mcp.json targeting targetPath.
func activeOwner(launchesDir, skipID, targetPath string) (manifest, bool) {
	entries, err := os.ReadDir(launchesDir)
	if err != nil {
		return manifest{}, false
	}
	wantDir := filepath.Dir(targetPath)
	wantBase := filepath.Base(targetPath)
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == skipID {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(launchesDir, entry.Name(), ManifestFile))
		if err != nil {
			continue
		}
		var other manifest
		if err := json.Unmarshal(raw, &other); err != nil || other.Path == "" {
			continue
		}
		if filepath.Base(other.Path) == wantBase && project.SameDir(filepath.Dir(other.Path), wantDir) {
			return other, true
		}
	}
	return manifest{}, false
}

func readTarget(path, relPath string) (doc map[string]any, servers map[string]any, createdFile bool, err error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, map[string]any{}, true, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("cannot read %s: %w", relPath, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, map[string]any{}, false, nil
	}
	doc, servers, err = parseExisting(raw, path)
	if err != nil {
		return nil, nil, false, err
	}
	return doc, servers, false, nil
}

func parseExisting(raw []byte, path string) (map[string]any, map[string]any, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, nil, fmt.Errorf("cannot merge into %s: existing file is not valid JSON: %w", path, err)
	}
	doc, ok := v.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("cannot merge into %s: existing file is not a valid JSON object", path)
	}
	servers := map[string]any{}
	if rawServers, exists := doc["mcpServers"]; exists {
		m, ok := rawServers.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf(`cannot merge into %s: "mcpServers" is not a JSON object`, path)
		}
		servers = m
	}
	return doc, servers, nil
}

func marshalDoc(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".jitso-mcp-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}
