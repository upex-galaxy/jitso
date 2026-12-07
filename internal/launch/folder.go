package launch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/upex-galaxy/jitso/internal/card"
	"github.com/upex-galaxy/jitso/internal/harness"
	"github.com/upex-galaxy/jitso/internal/jsonx"
	"github.com/upex-galaxy/jitso/internal/orca"
	"github.com/upex-galaxy/jitso/internal/project"
	"github.com/upex-galaxy/jitso/internal/shell"
	"github.com/upex-galaxy/jitso/internal/trust"
	"github.com/upex-galaxy/jitso/internal/workspacemcp"
)

// RepoMCPFile is the project's own MCP server table. Only command and args of
// the servers a build names are copied out of it, never env.
const RepoMCPFile = ".mcp.json"

// errNoServerTable is the error for a .mcp.json that is JSON null.
var errNoServerTable = errors.New(RepoMCPFile + " is null, not an object with mcpServers")

// folder is what writeFolder wrote and what the terminal is started with.
type folder struct {
	brief           string
	sessionID       string
	argv            []string
	title           string
	command         string
	workspaceMCPDir string
}

// writeFolder writes brief.md, mcp.json, card.txt and run.sh into dir, in
// this order of failure: the repo MCP table (when a server is named)
// and the named servers first, then the files.
func writeFolder(p prepared, d Deps, dir string) (folder, error) {
	// The repo table is read only when the launch names a server after
	// --mcp-exclude (defect N-26).
	var servers map[string]any
	var err error
	if len(projectNames(p.mcp)) > 0 {
		if servers, err = repoServers(filepath.Join(d.target().Primary, RepoMCPFile)); err != nil {
			return folder{}, err
		}
	}
	f := folder{brief: filepath.Join(dir, FileBrief)}
	if f.sessionID, err = p.adapter.NewSessionID(d.Rand); err != nil {
		return folder{}, err
	}
	b := p.profile.Build
	// The harness session takes the plain name, which is how a peer addresses
	// it; the terminal tab adds the mark that finds the launch.
	if f.title, err = shell.TerminalTitle(p.name, p.id); err != nil {
		return folder{}, err
	}
	in := harness.SpecInput{
		Name:          p.name,
		Model:         p.profile.Model,
		Effort:        p.profile.Effort,
		SessionID:     f.sessionID,
		MCPConfigPath: filepath.Join(dir, FileMCP),
		RepoRoot:      d.target().Primary,
		Checkout:      d.target().Checkout,
		MCPNames:      withoutCloud(p.mcp),
		RepoServers:   servers,
		UserServers:   p.userServers,
		Tools:         b.Tools,
		ToolsSet:      b.ToolsSet,
		AgentsMD:      b.AgentsMD,
		Subagents:     subagentsOf(p.profile.Subagents),

		OwnerSettings: ownerSettings(p.settings),
		UserLayer:     p.layer,
	}
	if p.args.Mode == ModeDirect {
		in.InitialPrompt = FirstPrompt(f.brief, p.profile.RouteScope)
	}
	if in.PackageDir, err = p.pkg.write(dir); err != nil {
		return folder{}, err
	}
	if in.PackageDir != "" {
		in.PackageSkills = p.pkg.skillNames()
	}
	in.GuardCommand = p.pkg.GuardCommand
	in.GuardBinary = p.pkg.GuardBinary
	in.GuardHome = p.pkg.Home
	in.LaunchDir = dir
	// A session in another repository cannot read the launch folder, which
	// holds its brief and takes its report, unless the harness is given it.
	in.LaunchDirAccess = d.target().Cross
	spec, err := p.adapter.Spec(in)
	if err != nil {
		return folder{}, err
	}
	f.argv = spec.Argv

	mcpJSON, err := jsonx.MarshalIndent(spec.MCPConfig, "  ")
	if err != nil {
		return folder{}, err
	}
	env := spec.Env
	if p.pkg.Home != "" {
		// The session's own jitso calls and its hooks work on the home
		// repository.
		env = append([]harness.EnvVar{{Name: project.HomeEnv, Value: p.pkg.Home}}, env...)
	}
	// The session finds its own row of `jitso fleet` by this id.
	env = append(env, harness.EnvVar{Name: LaunchIDEnv, Value: p.id})
	script, err := shell.RunScriptIn(spec.Cwd, env, spec.Argv)
	if err != nil {
		return folder{}, err
	}
	runSh := filepath.Join(dir, FileRunSh)
	type write struct {
		path, text string
		mode       os.FileMode
	}
	writes := []write{
		{f.brief, BriefFile(p.card, SessionSkillNames(b.SkillsFirst), p.briefText, FieldsBlock(p.profile.Fields), card.Rules(string(p.args.Mode), b.Budget.Set, dir)), 0o644},
		{in.MCPConfigPath, string(mcpJSON) + "\n", 0o644},
		{filepath.Join(dir, FileCard), p.card + "\n", 0o644},
	}
	for _, f := range spec.Files {
		path := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return folder{}, err
		}
		mode := f.Mode
		if mode == 0 {
			mode = 0o644
		}
		writes = append(writes, write{path, string(f.Data), mode})
	}
	writes = append(writes, write{runSh, script, 0o644})
	for _, w := range writes {
		if err := os.WriteFile(w.path, []byte(w.text), w.mode); err != nil {
			return folder{}, err
		}
		// A private file keeps its bits whatever the umask says.
		if w.mode != 0o644 {
			if err := os.Chmod(w.path, w.mode); err != nil {
				return folder{}, err
			}
		}
	}
	if err := os.Chmod(runSh, 0o755); err != nil {
		return folder{}, err
	}
	if spec.WorkspaceMCP != nil {
		if err := workspacemcp.Install(d.target().Checkout, spec.WorkspaceMCP.RelPath, dir, spec.WorkspaceMCP.Servers); err != nil {
			return folder{}, err
		}
		f.workspaceMCPDir = d.target().Checkout
	}

	if f.command, err = shell.CommandFor(runSh); err != nil {
		return folder{}, err
	}
	return f, nil
}

// repoServers reads the mcpServers table of the project's .mcp.json; the
// caller asks for it only when the launch names a server. A missing or broken
// file is an error. A top level that is not an object, or no table, is an
// empty table: a named server then fails as unknown.
func repoServers(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, errors.New(RepoMCPFile + " is not valid JSON: " + err.Error())
	}
	if v == nil {
		return nil, errNoServerTable
	}
	top, _ := v.(map[string]any)
	servers, _ := top["mcpServers"].(map[string]any)
	return servers, nil
}

// answerTrust handles the trust dialog of the new terminal. The folder Orca
// reports was already checked by trust.Policy.Place, so the dialog is
// confirmed for a trusted folder (defect N-22).
func answerTrust(adapter harness.Adapter, d Deps, policy trust.Policy, term orca.Terminal) (trust.Outcome, error) {
	screen := terminalScreen{orca: d.Orca, handle: term.Handle}
	return trust.Handle(adapter.TrustDialog(), screen, trust.Clock{Now: d.Now, Sleep: d.Sleep}, policy.Trusted(term.WorktreePath))
}

// terminalScreen is an Orca terminal as a trust.Screen.
type terminalScreen struct {
	orca   Orca
	handle string
}

func (s terminalScreen) Read() (string, error)  { return s.orca.ReadScreen(s.handle) }
func (s terminalScreen) Send(text string) error { return s.orca.SendText(s.handle, text) }
