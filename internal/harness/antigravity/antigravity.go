// Package antigravity is the Google Antigravity CLI (`agy`) adapter.
//
// Antigravity does not read a repository's .mcp.json and has no --mcp-config
// CLI flag; `agy plugin install` installs globally under ~/.gemini/config/ and
// would expose MCP servers across sessions. Instead, when a build names project
// MCP servers, the adapter writes an ephemeral workspace plugin inside the
// launch folder (<launch>/agy/.agents/plugins/j/) containing only command and
// args (never env or secrets) and passes --add-dir <launch>/agy to `agy`. The
// plugin name "j" keeps the tool prefix (`j_<server>_<tool>`) minimal so tool
// names stay under Antigravity's 64-character limit.
//
// Antigravity picks its own conversation id, so NewSessionID and TranscriptPath
// return "".
package antigravity

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/upex-galaxy/jitso/internal/harness"
	"github.com/upex-galaxy/jitso/internal/jsonx"
	"github.com/upex-galaxy/jitso/internal/settingsjson"
)

// Adapter is the Antigravity CLI (`agy`) adapter.
type Adapter struct{}

var _ harness.Adapter = Adapter{}

// ID is "antigravity".
func (Adapter) ID() string { return "antigravity" }

// Readiness is "tui-idle".
func (Adapter) Readiness() string { return "tui-idle" }

// Note is printed after the card of every antigravity launch.
const Note = "jitso: note: antigravity keeps the owner's global MCP servers and plugins; the build's servers are added via an ephemeral launch plugin (--add-dir)"

// Launch-folder paths for the ephemeral plugin and guard.
const (
	ConfigDir          = "agy"
	PluginName         = "j"
	PluginDir          = ConfigDir + "/.agents/plugins/" + PluginName
	PluginManifestFile = PluginDir + "/plugin.json"
	PluginMCPFile      = PluginDir + "/mcp_config.json"
	HooksFile          = ConfigDir + "/.agents/hooks.json"

	// MaxToolNameLen is Antigravity's limit for <plugin>_<server>_<tool>.
	MaxToolNameLen = 64
)

// Support: project MCP servers via ephemeral launch plugin, skills via
// --add-dir (.agents/skills), and project guard in .agents/hooks.json.
// No subagents, no tool allowlist, no AGENTS.md exclusion, no user/cloud MCP.
func (Adapter) Support() harness.Support {
	return harness.Support{
		MCP:              true,
		PackageFlag:      "add-dir",
		SkillsRoot:       ".agents/skills",
		ProjectGuard:     true,
		ProjectGuardFile: ".agents/hooks.json",
		Note:             Note,
	}
}

// Spec builds the argv and launch-folder files (ephemeral MCP plugin and/or
// guard hooks.json) for one launch.
func (Adapter) Spec(in harness.SpecInput) (harness.Spec, error) {
	mcp, err := harness.CopyServers(in.MCPNames, in.RepoServers, in.UserServers)
	if err != nil {
		return harness.Spec{}, err
	}
	mcp = resolveMCPPaths(mcp, in.RepoRoot)
	var files []harness.File
	if len(mcp.Servers) > 0 {
		for _, s := range mcp.Servers {
			if s.Def != nil {
				return harness.Spec{}, fmt.Errorf(`user mcp server "%s" cannot travel to antigravity`, s.Name)
			}
			// Prefix is "<plugin>_<server>_": must leave room for tool names under 64 chars.
			if len(PluginName)+1+len(s.Name)+1 >= MaxToolNameLen {
				return harness.Spec{}, fmt.Errorf(`mcp server "%s" name is too long for antigravity's 64-character tool name limit`, s.Name)
			}
		}
		manifest, err := pluginManifest()
		if err != nil {
			return harness.Spec{}, err
		}
		mcpData, err := jsonx.MarshalIndent(mcp, "  ")
		if err != nil {
			return harness.Spec{}, err
		}
		files = append(files,
			harness.File{Name: PluginManifestFile, Data: manifest},
			harness.File{Name: PluginMCPFile, Data: append(mcpData, '\n')},
		)
	}
	if in.GuardCommand != "" {
		files = append(files, harness.File{
			Name: HooksFile,
			Data: settingsjson.AntigravityFragment(in.GuardCommand),
		})
	}
	return harness.Spec{
		Argv:      Argv(in, len(files) > 0),
		MCPConfig: mcp,
		Files:     files,
	}, nil
}

func pluginManifest() ([]byte, error) {
	doc := jsonx.Object{
		{Key: "name", Value: PluginName},
		{Key: "displayName", Value: "JITSO launch MCP"},
		{Key: "version", Value: "0.1.0"},
		{Key: "description", Value: "Ephemeral MCP servers for a JITSO launch"},
	}
	out, err := jsonx.MarshalIndent(doc, "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// Argv is the agy argv for in, program first. --add-dir is repeatable in agy.
func Argv(in harness.SpecInput, hasConfigDir bool) []string {
	argv := []string{"agy", "--dangerously-skip-permissions"}
	if in.PackageDir != "" {
		argv = append(argv, "--add-dir", in.PackageDir)
	}
	if hasConfigDir {
		argv = append(argv, "--add-dir", filepath.Join(in.LaunchDir, ConfigDir))
	}
	if in.LaunchDirAccess {
		argv = append(argv, "--add-dir", in.LaunchDir)
	}
	argv = append(argv, "--model", in.Model)
	if in.Effort != "" {
		argv = append(argv, "--effort", in.Effort)
	}
	if in.InitialPrompt != "" {
		argv = append(argv, "-i", in.InitialPrompt)
	}
	return argv
}

// NewSessionID is "": agy picks its own conversation id.
func (Adapter) NewSessionID(io.Reader) (string, error) { return "", nil }

// TranscriptPath is "": agy picks its own conversation id at startup.
func (Adapter) TranscriptPath(cwd, session, home string) string { return "" }

// TrustDialog detects Antigravity CLI's workspace trust prompt
// ("Do you trust the contents of this project?" with "> Yes, I trust this folder"
// preselected, measured on agy 1.5.25; --dangerously-skip-permissions does not
// bypass it) and confirms with Enter. Antigravity itself then saves the trusted
// folder to ~/.gemini/antigravity-cli/settings.json.
func (Adapter) TrustDialog() harness.TrustDialog {
	return harness.TrustDialog{
		Detect: func(screen string) bool {
			return strings.Contains(screen, "Do you trust the contents of this project?") &&
				strings.Contains(screen, "Yes, I trust this folder")
		},
		ConfirmKeys: []string{"\r"},
	}
}

// resolveMCPPaths rewrites project-relative command and args paths to absolute
// paths anchored at repoRoot so ephemeral plugin MCP servers do not depend on
// the working directory agy chooses when spawning them.
func resolveMCPPaths(mcp harness.MCPConfig, repoRoot string) harness.MCPConfig {
	if repoRoot == "" || len(mcp.Servers) == 0 {
		return mcp
	}
	servers := make([]harness.MCPServer, len(mcp.Servers))
	for i, s := range mcp.Servers {
		s.Command = resolveCommand(s.Command, repoRoot)
		if len(s.Args) > 0 {
			args := make([]string, len(s.Args))
			for j, a := range s.Args {
				args[j] = resolveArg(a, repoRoot)
			}
			s.Args = args
		}
		servers[i] = s
	}
	return harness.MCPConfig{Servers: servers}
}

// resolveCommand resolves a relative command containing a path separator
// against repoRoot, leaving bare PATH commands and absolute paths unchanged.
func resolveCommand(cmd, repoRoot string) string {
	if cmd == "" || filepath.IsAbs(cmd) {
		return cmd
	}
	if strings.ContainsRune(cmd, '/') || (filepath.Separator != '/' && strings.ContainsRune(cmd, filepath.Separator)) {
		return filepath.Join(repoRoot, cmd)
	}
	return cmd
}

// resolveArg resolves a relative path argument (or --flag=path value) against
// repoRoot while leaving plain flags, URLs, scoped packages and absolute paths
// unchanged.
func resolveArg(arg, repoRoot string) string {
	if arg == "" || filepath.IsAbs(arg) {
		return arg
	}
	if strings.HasPrefix(arg, "-") {
		if k, v, ok := strings.Cut(arg, "="); ok && v != "" {
			if resolved := resolveRelativePath(v, repoRoot); resolved != v {
				return k + "=" + resolved
			}
		}
		return arg
	}
	return resolveRelativePath(arg, repoRoot)
}

func resolveRelativePath(value, repoRoot string) string {
	if value == "" || filepath.IsAbs(value) || strings.Contains(value, "://") || strings.HasPrefix(value, "@") {
		return value
	}
	if hasDotPrefix(value) {
		return filepath.Join(repoRoot, value)
	}
	candidate := filepath.Join(repoRoot, value)
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return value
}

func hasDotPrefix(p string) bool {
	return strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") ||
		strings.HasPrefix(p, `.\`) || strings.HasPrefix(p, `..\`)
}
