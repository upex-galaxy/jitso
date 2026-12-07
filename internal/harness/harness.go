// Package harness is the per-harness adapter interface and the launch spec
// types. Each harness is one package under harness/ implementing Adapter:
// claude (Claude Code), codex, opencode and pi. The launch code talks only to
// this interface, so it never names a harness flag.
package harness

import (
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/upex-galaxy/jitso/internal/jsconv"
	"github.com/upex-galaxy/jitso/internal/jsonx"
)

// Adapter builds what a harness needs to start one session.
type Adapter interface {
	// ID is the harness name a build's harness field selects, for example "claude".
	ID() string
	// Spec builds the argv (program first), the environment additions and the
	// strict MCP file contents for one launch. It fails on an MCP server name
	// the repo's own server table does not define.
	Spec(SpecInput) (Spec, error)
	// NewSessionID reads a fresh session id from rand, so the transcript can
	// be found later without guessing.
	NewSessionID(rand io.Reader) (string, error)
	// TranscriptPath is where the harness writes the transcript of session
	// when it runs in cwd with the given home.
	TranscriptPath(cwd, session, home string) string
	// Readiness is the signal `orca terminal wait --for` waits on.
	Readiness() string
	// TrustDialog is how the harness shows its trust-this-folder dialog.
	TrustDialog() TrustDialog
	// Support is what the harness can honor. A build that asks for more is
	// rejected by launch and reported by build validate: an adapter never
	// drops a field it cannot honor.
	Support() Support
}

// SettingsSource is the optional part of an adapter whose launched session
// reads none of the owner's user settings, so what the owner chose there has
// to travel with the launch.
type SettingsSource interface {
	// OwnerSettings reads the owner's user settings and returns what travels.
	// It never fails a launch: a file it cannot use is an empty result, and a
	// file that is not JSON also a warning line for stderr.
	OwnerSettings(OwnerSettingsInput) OwnerSettings
}

// OwnerSettingsInput is where and how an adapter reads the owner's settings.
type OwnerSettingsInput struct {
	// Home is $HOME; LookupEnv is os.LookupEnv.
	Home      string
	LookupEnv func(string) (string, bool)
	// Checkout is the checkout the worker goes into: the keys its own
	// project settings define are the project's.
	Checkout string
	// Exclude and Include are the settings block of the owner's JITSO config:
	// extra keys to cut, and cut keys to let travel.
	Exclude, Include []string
}

// OwnerSettings is what travels from the owner's settings, as the adapter
// writes it.
type OwnerSettings struct {
	// Doc is the top-level keys that travel, each with its value.
	Doc map[string]any
	// Copied and Cut are key names only, sorted: the keys of the owner's file
	// that travel and the ones that do not. Never a value.
	Copied, Cut []string
	// Warning is one line for stderr, "" for none.
	Warning string
}

// UserLayerSource is the optional part of an adapter that can start a session
// with its user settings layer on (Claude Code with claude.ai connectors): the
// owner's own settings then apply as they are, so what travels with the launch
// is a set of overrides that cuts the owner's context, never a copy.
type UserLayerSource interface {
	UserLayer(UserLayerInput) UserLayer
}

// CloudConnector is one claude.ai connector a launch loads.
type CloudConnector struct {
	// Name is the name as the build writes it after cloud:.
	Name string
	// URL is the address `claude mcp list` printed for it.
	URL string
}

// UserLayerInput is what an adapter needs to cut the user layer of one launch.
type UserLayerInput struct {
	// Home is $HOME; LookupEnv is os.LookupEnv.
	Home      string
	LookupEnv func(string) (string, bool)
	// Checkout is the checkout the worker goes into: the skills it owns stay
	// visible.
	Checkout string
	// Servers are the names of the MCP servers of the launch's own mcp file,
	// as the session sees them; Connectors the claude.ai connectors to load.
	Servers    []string
	Connectors []CloudConnector
	// KeepSkills are the skills the session must keep: the ones the launch
	// carries.
	KeepSkills []string
}

// UserLayer is the overrides of a launch that reads the user settings layer.
type UserLayer struct {
	// Doc is the top-level keys of the overrides, each with its value.
	Doc map[string]any
	// Overrides are the key names of Doc, sorted. Never a value.
	Overrides []string
	// Cloud are the connector names as the build wrote them, in order.
	Cloud []string
	// GuardRegistered is true when the owner's user settings already register
	// the guard on all its slots.
	GuardRegistered bool
	// Warning is one line for stderr, "" for none.
	Warning string
}

// Support is what one harness can give a session.
type Support struct {
	// Subagents: the session can get the build's subagents.
	Subagents bool
	// Tools: the session's tools can be limited to the build's list.
	Tools bool
	// AgentsMDExclude: agents_md: exclude can keep the instruction files out.
	AgentsMDExclude bool
	// MCP: the session can get MCP servers; false means it gets none, so a
	// build must name none.
	MCP bool
	// WorkspaceMCP: the session receives project MCP servers by merging them
	// into a project-scoped file in the target checkout (cleaned on close/reap),
	// so the target checkout path must be known before the terminal starts.
	WorkspaceMCP bool
	// UserMCP: a user:<name> server can travel.
	UserMCP bool
	// CloudMCP: a cloud:<name> claude.ai connector can be loaded
	// (UserLayerSource).
	CloudMCP bool
	// PackageFlag is how the launch package folder reaches the session, as
	// the package.flag of the launch event: add-dir, skill or config. "" means
	// the harness cannot load skills from it: a user:<name> skill is
	// rejected, and the jitso skill is left to the session's own
	// .agents/skills.
	PackageFlag string
	// SkillsRoot is the relative folder inside the launch package (and the
	// checkout) where skills live, for example ".agents/skills". Empty
	// defaults to ".claude/skills".
	SkillsRoot string
	// ProjectGuard: the harness reads the guard a project registers in
	// ProjectGuardFile (default ".claude/settings.json"), so a launch carries
	// the guard only when the project lacks it. False: every launch carries it.
	ProjectGuard bool
	// ProjectGuardFile is the relative path of the project guard file when
	// ProjectGuard is true. Empty defaults to ".claude/settings.json".
	ProjectGuardFile string
	// Note is one line printed on stdout right after the card of every
	// launch of this harness (a dry run too), "" for none.
	Note string
}

// SpecInput is what an adapter needs for one launch. Paths are absolute.
type SpecInput struct {
	Model     string
	Effort    string
	SessionID string
	// Name is the session name, plain characters only (the --name allowlist).
	// An adapter passes it only when its harness has a launch flag for a
	// session name (claude and pi do; codex and opencode have none for their
	// interactive session); "" passes nothing.
	Name string
	// OwnerSettings is what SettingsSource returned for this launch, the
	// zero value for none.
	OwnerSettings OwnerSettings
	// UserLayer is set when the launch loads claude.ai connectors: the
	// session reads the user settings layer and these are the overrides.
	// OwnerSettings is then empty.
	UserLayer *UserLayer
	// MCPConfigPath is the strict MCP file written for this launch.
	MCPConfigPath string
	// RepoRoot is the primary checkout of the target repository, where .mcp.json
	// lives. Adapters that anchor relative MCP paths resolve them against it.
	RepoRoot string
	// Checkout is the target checkout directory where the session runs.
	// Adapters that merge workspace MCP files write into Checkout and set
	// Spec.Cwd so the harness starts in that directory.
	Checkout string
	// MCPNames are the servers the session gets, in order.
	MCPNames []string
	// RepoServers is the mcpServers table of the repo's .mcp.json, as decoded JSON.
	RepoServers map[string]any
	// UserServers are the copied definitions of the user servers among
	// MCPNames, keyed by the name as the build writes it (user:<name>).
	UserServers map[string]jsonx.Object
	// Tools is the build's tool allowlist; ToolsSet false means the harness
	// default, which is not the same as an empty list.
	Tools    []string
	ToolsSet bool
	// AgentsMD is the build's agents_md value: "full" or "exclude".
	AgentsMD string
	// Subagents are the subagent-tier builds the session may call, in order.
	Subagents []Subagent
	// InitialPrompt is the first prompt (direct mode); "" for none (fleet mode).
	InitialPrompt string
	// PackageDir is the folder of what travels with the launch, whose
	// .claude/skills the session loads; "" when nothing travels.
	PackageDir string
	// PackageSkills are the names of the skills written under
	// PackageDir/.claude/skills, in order.
	PackageSkills []string
	// GuardCommand is the guard hook command the session's settings carry,
	// "" when the project registers the guard itself.
	GuardCommand string
	// GuardBinary is the absolute path of the binary GuardCommand runs, for
	// the harnesses that run the guard from a generated plugin file; "" when
	// no guard travels.
	GuardBinary string
	// GuardHome is the home repository of a launch into another repository,
	// which a generated guard plugin passes to the guard as JITSO_PROJECT; ""
	// otherwise. GuardCommand then carries it as a prefix.
	GuardHome string
	// LaunchDir is the launch folder, .jitso/launches/<id>; Files of the Spec
	// are written under it.
	LaunchDir string
	// LaunchDirAccess asks the adapter to give the session the launch folder
	// as an extra readable and writable folder, for a session that runs in
	// another repository. An adapter with no such flag ignores it.
	LaunchDirAccess bool
}

// Subagent is one helper a session may call, from a subagent-tier build.
type Subagent struct {
	Name        string
	Description string
	Prompt      string
	// Model is the helper's model, "" for the harness default.
	Model string
	// Tools is the helper's tool allowlist; ToolsSet false means none given.
	Tools    []string
	ToolsSet bool
}

// Spec is what a launch writes and starts.
type Spec struct {
	// Argv is the full command, program first, as a list: never shell text.
	Argv []string
	// Cwd is the working directory run.sh changes into before execing Argv,
	// "" to inherit the terminal's working directory.
	Cwd string
	// Env are variables run.sh exports before it execs Argv, in order.
	Env []EnvVar
	// MCPConfig is the strict MCP file contents.
	MCPConfig MCPConfig
	// WorkspaceMCP, when non-nil, is merged into the target checkout's
	// project-scoped MCP file before the session starts and cleaned up on
	// rollback, close or reap.
	WorkspaceMCP *WorkspaceMCP
	// Files are extra files the launch writes under its folder before the
	// session starts (a harness config, a guard plugin), in order.
	Files []File
}

// WorkspaceMCP describes project-scoped MCP entries merged into
// <checkout>/<RelPath> for the lifetime of a launch.
type WorkspaceMCP struct {
	// RelPath is the file path relative to the target checkout, with / separators.
	RelPath string
	// Servers are the entries to merge under mcpServers.
	Servers MCPConfig
}

// File is one extra file of a launch folder.
type File struct {
	// Name is the path under the launch folder, with / separators.
	Name string
	Data []byte
	// Mode is the permission bits of the file, 0 for 0644.
	Mode fs.FileMode
}

// EnvVar is one exported variable.
type EnvVar struct {
	Name  string
	Value string
}

// MCPServer is one MCP server as the launcher copies it. A project server
// travels by name, command and args only: its env is never copied. A user
// server travels as Def, the definition with variable references only.
type MCPServer struct {
	Name    string
	Command string
	Args    []string
	// Def, when set, is written as the server's whole entry.
	Def jsonx.Object
}

// MCPConfig is the strict MCP file. It marshals as
// {"mcpServers": {"<name>": {"command": ..., "args": [...]}}} with the servers
// in slice order.
type MCPConfig struct {
	Servers []MCPServer
}

// MarshalJSON writes the servers in order, args never null.
func (c MCPConfig) MarshalJSON() ([]byte, error) {
	servers := jsonx.Object{}
	for _, s := range c.Servers {
		if s.Def != nil {
			servers = append(servers, jsonx.Field{Key: s.Name, Value: s.Def})
			continue
		}
		args := s.Args
		if args == nil {
			args = []string{}
		}
		servers = append(servers, jsonx.Field{Key: s.Name, Value: jsonx.Object{{Key: "command", Value: s.Command}, {Key: "args", Value: args}}})
	}
	return jsonx.Object{{Key: "mcpServers", Value: servers}}.MarshalJSON()
}

// TrustDialog is how a harness shows its trust dialog and how to answer yes.
type TrustDialog struct {
	// Detect reports whether the screen text is the dialog.
	Detect func(screen string) bool
	// ConfirmKeys are raw key strings, sent in order, that confirm trust.
	ConfirmKeys []string
}

// CopyServers copies command and args of each named project server from the
// repo's table. env and every other key are dropped on purpose. A name the
// table does not define, or one without a string command, is an error. A
// user:<name> server is written as its copied definition, under its plain
// name.
func CopyServers(names []string, repoServers map[string]any, userServers map[string]jsonx.Object) (MCPConfig, error) {
	cfg := MCPConfig{Servers: []MCPServer{}}
	for _, name := range names {
		if def, ok := userServers[name]; ok {
			_, plain, _ := strings.Cut(name, ":")
			cfg.Servers = append(cfg.Servers, MCPServer{Name: plain, Def: def})
			continue
		}
		server, _ := repoServers[name].(map[string]any)
		command, ok := server["command"].(string)
		if !ok {
			return MCPConfig{}, fmt.Errorf(`MCP server "%s" is not in the repo MCP config`, name)
		}
		args := []string{}
		if list, ok := server["args"].([]any); ok {
			args = jsconv.Strings(list)
		}
		cfg.Servers = append(cfg.Servers, MCPServer{Name: name, Command: command, Args: args})
	}
	return cfg, nil
}

// NoTrustDialog is the dialog of a harness that never shows one.
func NoTrustDialog() TrustDialog {
	return TrustDialog{Detect: func(string) bool { return false }}
}

// NewUUID is a random version 4 UUID read from rand.
func NewUUID(rand io.Reader) (string, error) {
	var b [16]byte
	if _, err := io.ReadFull(rand, b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
