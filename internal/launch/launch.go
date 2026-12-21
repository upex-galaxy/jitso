package launch

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/upex-galaxy/jitso/internal/brief"
	"github.com/upex-galaxy/jitso/internal/card"
	"github.com/upex-galaxy/jitso/internal/catalog"
	"github.com/upex-galaxy/jitso/internal/fail"
	"github.com/upex-galaxy/jitso/internal/harness"
	"github.com/upex-galaxy/jitso/internal/harness/antigravity"
	"github.com/upex-galaxy/jitso/internal/harness/claude"
	"github.com/upex-galaxy/jitso/internal/harness/codex"
	"github.com/upex-galaxy/jitso/internal/harness/opencode"
	"github.com/upex-galaxy/jitso/internal/harness/pi"
	"github.com/upex-galaxy/jitso/internal/jsconv"
	"github.com/upex-galaxy/jitso/internal/jsonx"
	"github.com/upex-galaxy/jitso/internal/orca"
	"github.com/upex-galaxy/jitso/internal/profile"
	"github.com/upex-galaxy/jitso/internal/project"
	"github.com/upex-galaxy/jitso/internal/registry"
	"github.com/upex-galaxy/jitso/internal/trust"
	"github.com/upex-galaxy/jitso/internal/workspacemcp"
)

// Orca is the part of the Orca client a launch uses.
type Orca interface {
	CreateTerminal(worktree, title, command string) (orca.Terminal, error)
	WaitIdle(handle string, timeoutMS int) orca.Wait
	ReadScreen(handle string) (string, error)
	SendText(handle, text string) error
	CloseTerminal(handle string) error
	Call(args []string) (map[string]any, error)
	RepoPaths() ([]string, error)
}

// Adapters are the harnesses a build's harness field may name.
var Adapters = map[string]harness.Adapter{
	claude.Adapter{}.ID():      claude.Adapter{},
	codex.Adapter{}.ID():       codex.Adapter{},
	antigravity.Adapter{}.ID(): antigravity.Adapter{},
	opencode.Adapter{}.ID():    opencode.Adapter{},
	pi.Adapter{}.ID():          pi.Adapter{},
}

// Deps is everything a launch reads, writes or calls.
type Deps struct {
	// Root is the home repository: the builds and .jitso/ come from its
	// primary checkout.
	Root project.Root
	// Target is the repository the worker goes into (ResolveTarget); the zero
	// value is Root.
	Target Target
	// Catalog is the catalog of the home repository as checked against the
	// target.
	Catalog  *catalog.Catalog
	Registry registry.Store
	Orca     Orca
	// OrcaMissing says why Orca cannot be asked, nil when it can. A dry run of
	// a launch into another repository needs it; nil means it can.
	OrcaMissing func() error
	// Home is $HOME: the transcripts and the owner's user settings live under
	// it.
	Home string
	// Cwd is the working directory a relative --brief is read from.
	Cwd   string
	Now   func() time.Time
	Sleep func(time.Duration)
	Rand  io.Reader
	// Out prints one line on stdout, Warn one line on stderr.
	Out  func(string)
	Warn func(string)
	// TrustExtra are extra trusted folders (tests only; no flag sets it).
	TrustExtra []string
	// Executable is os.Executable: the guard a launch carries runs this
	// binary.
	Executable func() (string, error)
	// ListConnectors is the output of `claude mcp list`, for a launch that
	// names claude.ai connectors; nil runs the real one (runMCPList) on PATH.
	ListConnectors func() (string, error)
	// Git runs git for the preflight of a cloud launch; nil runs the real one.
	Git GitRunner
	// LookupEnv is os.LookupEnv: a launch checks that the variables a user
	// MCP server refers to are set, never what they hold, and asks it where the
	// harness keeps the user settings (harness.SettingsSource).
	LookupEnv func(string) (string, bool)
}

// target is Deps.Target, or Root when it is not set.
func (d Deps) target() Target {
	if d.Target.Primary == "" {
		return Target{Root: d.Root}
	}
	return d.Target
}

// Run launches a, already parsed and checked (Parse, Args.Check). After the
// build, the brief and the parent are validated it warns about each
// --mcp-exclude name the build does not list (stderr, the launch goes on) and
// prints the card; a dry run stops there. A real launch then executes (see execute). A
// launch into another repository first checks that Orca has it registered, a
// dry run too, and writes nothing when it has not.
func Run(a Args, d Deps) error {
	p, err := profile.Resolve(profile.Request{Build: a.Build, Fields: a.Fields}, d.Catalog)
	if err != nil {
		return err
	}
	for _, w := range p.Build.Warnings {
		d.Warn(w)
	}
	if a.Cloud {
		return runCloud(a, d, p)
	}
	adapter, harnessName, ok := adapterOf(p.Build)
	if !ok {
		return fail.Rejectedf(`no adapter for harness "%s"`, harnessName)
	}
	if problems := append(ModelProblems(p.Build, adapter.ID()), SupportProblems(p.Build, adapter)...); len(problems) > 0 {
		return fail.Rejected(strings.Join(problems, "; "))
	}
	target := d.target()
	home := ""
	if target.Cross {
		home = d.Root.Primary
	}
	carried, err := planPackage(p.Build, d.Catalog.Config.User, target.Checkout, home, d.Executable, adapter.Support())
	if err != nil {
		return err
	}
	mcp := MCPAfterExclude(p.MCP, a.MCPExclude)
	if adapter.Support().WorkspaceMCP && len(projectNames(mcp)) > 0 && a.Worktree != nil {
		if _, ok := trust.SelectorPath(*a.Worktree); !ok {
			return fail.Rejectedf(`harness "%s" with MCP servers needs a worktree path (omit --worktree, or pass path:<dir> or id:<uuid>::<dir>) so JITSO can write .agents/mcp_config.json before the session starts`, adapter.ID())
		}
	}
	lookup := d.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	users, unset, err := userServers(mcp, d.Catalog.Config.User, lookup)
	if err != nil {
		return err
	}
	// A claude.ai connector is found by name in `claude mcp list`; a launch
	// that loads one reads the user settings layer (harness.UserLayerSource).
	var layer *harness.UserLayer
	if names := cloudItems(mcp); len(names) > 0 {
		source, ok := adapter.(harness.UserLayerSource)
		if !ok {
			return fail.Rejectedf(`harness "%s" cannot give a session claude.ai connectors`, adapter.ID())
		}
		list := d.ListConnectors
		if list == nil {
			list = func() (string, error) { return runMCPList(adapter.ID(), ConnectorsTimeout) }
		}
		connectors, err := resolveConnectors(names, list)
		if err != nil {
			return err
		}
		l := source.UserLayer(harness.UserLayerInput{
			Home: d.Home, LookupEnv: lookup, Checkout: target.Checkout,
			Servers: serverNames(mcp), Connectors: connectors, KeepSkills: carried.skillNames(),
		})
		if l.Warning != "" {
			d.Warn(l.Warning)
		}
		// The session reads the owner's hooks itself: the guard goes in only
		// when the user layer does not register it already.
		if l.GuardRegistered && carried.Home == "" {
			carried.GuardCommand, carried.GuardBinary = "", ""
		}
		if carried.GuardCommand != "" {
			l.Overrides = append(l.Overrides, "hooks")
			sort.Strings(l.Overrides)
		}
		layer = &l
	}

	briefPath, err := brief.ResolvePath(a.Brief, d.Cwd, AllowedBriefDirs(d.Root.StateDir()))
	if err != nil {
		return err
	}
	data, err := os.ReadFile(briefPath)
	if err != nil {
		return err
	}
	briefText := string(data)
	var failures []brief.Failure
	if pointed, isPointer := brief.Pointer(briefText); isPointer {
		briefText, failures, err = readTarget(pointed, a.BriefLanguage, d.Root.Primary)
		if err != nil {
			return err
		}
	} else {
		failures = brief.Check(briefText, a.BriefLanguage, citedIn(a, target, d.Root.Primary))
	}
	// The brief checks are advice: each failed one is a warning.
	for _, f := range failures {
		d.Warn("jitso: warning: " + f.Warning())
	}

	lineage, err := lineageOf(a.Parent, d.Registry)
	if err != nil {
		return err
	}

	var random [2]byte
	if _, err := io.ReadFull(d.Rand, random[:]); err != nil {
		return err
	}
	id := ID(d.Now(), random)
	launches, err := registry.ReadLaunches(d.Registry)
	if err != nil {
		return err
	}
	base := p.Build.ID
	if a.Name != nil {
		base = *a.Name
	}
	name := SessionName(base, id, launches)
	// The card's launch line is for the session it starts, so across
	// repositories it follows the package.json of the folder that session is in.
	commandRoot := d.Root.Primary
	if target.Cross {
		commandRoot = target.Checkout
	}
	pkg, _ := os.ReadFile(filepath.Join(commandRoot, "package.json"))
	shown := Card(id, name, a.Mode, p, mcp, card.LaunchCommand(pkg))
	if target.Cross {
		shown.Target, shown.Home = target.Primary, home
	}
	cardText := card.Render(shown)
	for _, u := range UnknownExcludes(p.MCP, a.MCPExclude) {
		hint := ""
		if u.Hint != "" {
			hint = ` (did you mean "` + u.Hint + `"?)`
		}
		d.Warn("jitso: warning: --mcp-exclude \"" + u.Name + "\" is not an MCP server of build " + p.Build.ID + hint + "; nothing excluded")
	}
	for _, w := range unset {
		d.Warn(w)
	}
	// The session reads no user settings, so what its harness takes from the
	// owner's travels with the launch. A config of the owner's that cannot be
	// read fails the launch, because the cuts in it could not be applied.
	var settings *harness.OwnerSettings
	settingsLine := ""
	if layer != nil {
		settingsLine = UserLayerLine(layer.Cloud, layer.Overrides)
	} else if source, ok := adapter.(harness.SettingsSource); ok {
		user := d.Catalog.Config.User
		if user.Err != nil {
			return user.Err
		}
		owner := source.OwnerSettings(harness.OwnerSettingsInput{Home: d.Home, LookupEnv: lookup, Checkout: target.Checkout, Exclude: user.SettingsExclude, Include: user.SettingsInclude})
		if owner.Warning != "" {
			d.Warn(owner.Warning)
		}
		settings, settingsLine = &owner, SettingsLine(owner)
	}
	asked := false
	if target.Cross {
		if asked, err = checkTarget(a, d, target); err != nil {
			return err
		}
	}
	if a.DryRun {
		d.Out(cardText)
		if note := adapter.Support().Note; note != "" {
			d.Out(note)
		}
		if note := crossNote(target, adapter); note != "" {
			d.Out(note)
		}
		if settingsLine != "" {
			d.Out(settingsLine)
		}
		if layer != nil {
			d.Out(UserLayerNote)
		}
		if asked {
			d.Out(DryRunAskedLine)
		} else {
			d.Out(DryRunLine)
		}
		return nil
	}
	return execute(prepared{args: a, profile: p, adapter: adapter, mcp: mcp, briefText: briefText, id: id, name: name, settings: settings, settingsLine: settingsLine, layer: layer, card: cardText, lineage: lineage, pkg: carried, userServers: users}, d)
}

// CrossNoteFormat is the card note of a launch into another repository whose
// harness has no flag to be given the launch folder.
const CrossNoteFormat = "cross-repo: %s cannot be given the launch folder, so the session may not be able to read its brief or write its report there"

// crossNote is the note for a launch into another repository with a harness
// that cannot be given the launch folder (only Claude Code and Antigravity can
// via --add-dir), "" otherwise.
func crossNote(target Target, adapter harness.Adapter) string {
	if !target.Cross || adapter.ID() == "claude" || adapter.ID() == "antigravity" {
		return ""
	}
	return fmt.Sprintf(CrossNoteFormat, adapter.ID())
}

// checkTarget refuses a target Orca has not registered: a real launch also
// fails when the list cannot be read, a dry run only warns, because it opens
// nothing. asked is true when Orca was called.
func checkTarget(a Args, d Deps, target Target) (asked bool, err error) {
	skipped := func(why error) {
		d.Warn("jitso: warning: could not check that Orca has " + target.Primary + " registered (" + why.Error() + "); a launch checks it")
	}
	if a.DryRun && d.OrcaMissing != nil {
		if missing := d.OrcaMissing(); missing != nil {
			skipped(missing)
			return false, nil
		}
	}
	ok, err := registered(d.Orca, target.Primary)
	switch {
	case err != nil && a.DryRun:
		skipped(err)
		return true, nil
	case err != nil:
		return true, err
	case !ok:
		return true, unregistered(target.Primary)
	}
	return true, nil
}

// citedIn is the existence probe of a brief's cited paths: a relative path
// may be a file of the folder the worker runs in (a --worktree path:<folder>),
// of the target repository's primary checkout or of the home one, probed in
// that order.
func citedIn(a Args, target Target, home string) func(string) bool {
	probes := []func(string) bool{brief.Exists(target.Primary), brief.Exists(home)}
	if folder := worktreeFolder(a); folder != "" {
		probes = append([]func(string) bool{brief.Exists(folder)}, probes...)
	}
	return func(path string) bool {
		return slices.ContainsFunc(probes, func(exists func(string) bool) bool { return exists(path) })
	}
}

// worktreeFolder is the folder of a --worktree path:<folder> selector, "" for
// any other selector (id:, a name, none) or a relative path.
func worktreeFolder(a Args) string {
	selector := deref(a.Worktree)
	path, ok := trust.SelectorPath(selector)
	if !ok || !strings.HasPrefix(selector, "path:") || !filepath.IsAbs(path) {
		return ""
	}
	return project.Real(path)
}

// readTarget is the text of a pointer brief: the target is resolved inside the
// primary checkout (a target the path guard refuses is rejected) and read, and
// its text takes the place of the brief. The failures are those of the checks
// that text owes.
func readTarget(target, language, root string) (string, []brief.Failure, error) {
	path, err := brief.ResolveTarget(target, root)
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	text := string(data)
	return text, brief.CheckTarget(text, language), nil
}

// lineageOf finds the parent launch: its root and its depth plus one. An
// unknown parent is a rejection, also on a dry run.
func lineageOf(parent *string, store registry.Store) (Lineage, error) {
	if parent == nil {
		return Lineage{}, nil
	}
	launches, err := registry.ReadLaunches(store)
	if err != nil {
		return Lineage{}, err
	}
	l, ok := registry.Find(launches, *parent)
	if !ok {
		return Lineage{}, fail.Rejected("unknown parent launch " + *parent)
	}
	root, _ := l.Launch.String("root")
	depth, _ := l.Launch.Number("depth")
	return Lineage{Parent: parent, Root: root, Depth: int(depth) + 1}, nil
}

// prepared is a validated launch, ready to execute.
type prepared struct {
	args      Args
	profile   profile.Profile
	adapter   harness.Adapter
	mcp       []string
	briefText string
	id        string
	// name is the session name.
	name string
	// settings is what travels from the owner's user settings, nil when the
	// harness takes none; settingsLine is the line that names the keys.
	settings     *harness.OwnerSettings
	settingsLine string
	// layer is the user settings layer of a launch that loads claude.ai
	// connectors, nil for a copy launch.
	layer   *harness.UserLayer
	card    string
	lineage Lineage
	pkg     Package
	// userServers are the copied definitions of the user servers in mcp.
	userServers map[string]jsonx.Object
}

// execute writes the launch folder and starts the session. It creates
// .jitso/launches/<id>/ with os.Mkdir, so the folder is new, and removes
// exactly that folder when anything fails before the registry line is
// appended: a file, the terminal, the idle wait, a refused
// trust dialog, worker-start, the registry lock. A terminal it opened is
// closed first. Once the line is written nothing is removed.
//
// The folder is checked on every launch (defect N-22): a selector that names a
// path is checked before anything is written or Orca is called, and the folder
// Orca reports is checked right after terminal create, before the idle wait.
func execute(p prepared, d Deps) (err error) {
	target := d.target()
	policy := policyOf(target, d.TrustExtra)
	selector := openSelector(p.args, d.Root, target)
	if why := policy.Precheck(deref(p.args.Worktree)); why != "" {
		return fail.Rejected(why)
	}
	launches := filepath.Join(d.Root.StateDir(), "launches")
	if err := os.MkdirAll(launches, 0o755); err != nil {
		return err
	}
	dir := filepath.Join(launches, p.id)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	registered := false
	defer func() {
		if !registered {
			_ = workspacemcp.Cleanup(d.Root.StateDir(), p.id)
			os.RemoveAll(dir)
		}
	}()

	files, err := writeFolder(p, d, dir)
	if err != nil {
		return err
	}
	term, err := d.Orca.CreateTerminal(selector, files.title, files.command)
	if err != nil {
		return err
	}
	abandon := func() {
		// A tab that cannot be closed is not registered either, so `fleet` and
		// `reap` cannot find it: name it so the owner can close it by hand.
		if err := d.Orca.CloseTerminal(term.Handle); err != nil {
			d.Warn("jitso: warning: could not close terminal " + term.Handle + " (" + err.Error() + "); close it by hand, it is not registered")
		}
	}
	if why := policy.Place(term.WorktreePath, deref(p.args.Worktree)); why != "" {
		abandon()
		return fail.Rejected(why)
	}
	if files.workspaceMCPDir != "" && term.WorktreePath != "" && !project.SameDir(term.WorktreePath, files.workspaceMCPDir) {
		d.Warn("jitso: warning: workspace MCP config was written in " + files.workspaceMCPDir + " but Orca opened the terminal in " + term.WorktreePath)
	}

	outcome, err := awaitReady(p, d, policy, term)
	if err != nil {
		abandon()
		return err
	}
	if p.args.Mode == ModeFleet {
		start := []string{"orchestration", "worker-start", "--run", deref(p.args.Run), "--spec-file", files.brief, "--terminal", term.Handle}
		if selector != "" {
			start = append(start, "--worktree", selector)
		}
		if p.args.Item != nil {
			start = append(start, "--item", *p.args.Item)
		}
		receipt, err := d.Orca.Call(start)
		if err != nil {
			abandon()
			return err
		}
		if task, found := TaskID(receipt); found {
			p.args.Task = &task
		} else {
			d.Warn("jitso: warning: orchestration worker-start returned no task id; the launch is registered with a null task")
		}
	}

	transcript := ""
	if term.WorktreePath != "" {
		transcript = p.adapter.TranscriptPath(term.WorktreePath, files.sessionID, d.Home)
	}
	repoPath, home := "", ""
	if target.Cross {
		repoPath, home = target.Primary, d.Root.Primary
	}
	event := Event(EventInput{
		ID: p.id, Name: p.name, Args: p.args, Profile: p.profile, MCP: p.mcp, Lineage: p.lineage,
		Repo: filepath.Base(target.Primary), RepoPath: repoPath, Home: home, Harness: p.adapter.ID(), Argv: files.argv, Prompted: p.args.Mode == ModeDirect,
		BriefPath: files.brief, BriefText: p.briefText, SessionID: files.sessionID,
		Cwd: term.WorktreePath, Transcript: transcript, Trust: outcome, Terminal: term.Handle, Title: files.title, Now: d.Now(),
		Package:  p.pkg.Ref(),
		Settings: settingsRef(p.settings, p.layer),
	})
	if err := d.Registry.Append(event); err != nil {
		abandon()
		return err
	}
	registered = true

	d.Out(p.card)
	if note := p.adapter.Support().Note; note != "" {
		d.Out(note)
	}
	if note := crossNote(target, p.adapter); note != "" {
		d.Out(note)
	}
	if p.settingsLine != "" {
		d.Out(p.settingsLine)
	}
	if p.layer != nil {
		d.Out(UserLayerNote)
	}
	if outcome == trust.Timeout {
		d.Warn("jitso: the trust dialog of terminal " + term.Handle + " did not clear in 10 s; the launch is registered")
	}
	return nil
}

// awaitReady waits for the terminal to be idle and answers its trust dialog.
// A wait Orca reports as blocked by the trust dialog goes straight to the
// dialog, then waits once more; any other blocked reason is a failure that
// names it, and a wait that is neither idle nor blocked is the idle timeout.
// A refused dialog is a rejection (exit 2); the caller closes the terminal.
func awaitReady(p prepared, d Deps, policy trust.Policy, term orca.Terminal) (trust.Outcome, error) {
	first := d.Orca.WaitIdle(term.Handle, IdleTimeoutMS)
	if !first.Idle && first.Blocked != orca.TrustBlock {
		return "", notIdle(p, term, first)
	}
	outcome, err := answerTrust(p.adapter, d, policy, term)
	if err != nil {
		return "", err
	}
	if outcome == trust.Refused {
		return "", fail.Rejected(policy.Untrusted(term.WorktreePath, deref(p.args.Worktree)))
	}
	if !first.Idle {
		if again := d.Orca.WaitIdle(term.Handle, IdleTimeoutMS); !again.Idle {
			return "", notIdle(p, term, again)
		}
	}
	return outcome, nil
}

// notIdle is the failure of a wait that did not end idle.
func notIdle(p prepared, term orca.Terminal, w orca.Wait) error {
	if w.Blocked != "" {
		if w.Blocked == orca.TrustBlock && p.adapter.ID() == "antigravity" {
			return fail.Envf("terminal %s is blocked (%s); it was closed. On a new folder, agy usually saves the folder as trusted on this first attempt, so re-running the launch succeeds (or add the folder to trustedWorkspaces in ~/.gemini/antigravity-cli/settings.json)", term.Handle, w.Blocked)
		}
		return fail.Envf("terminal %s is blocked (%s); it was closed", term.Handle, w.Blocked)
	}
	return fail.Envf("terminal %s did not reach %s in %d s; it was closed", term.Handle, p.adapter.Readiness(), IdleTimeoutMS/1000)
}

// TaskID is the Task id of a worker-start receipt: taskId, else task_id, else
// the id of a task object (id or taskId), else the taskId of a worker or a
// dispatch object, else a task that is itself a string. The shape of the
// receipt was not measured against a live Orca; it follows the worker-list
// record, whose entries carry taskId.
func TaskID(receipt map[string]any) (string, bool) {
	if id, ok := text(receipt["taskId"]); ok {
		return id, true
	}
	if id, ok := text(receipt["task_id"]); ok {
		return id, true
	}
	if id, ok := text(receipt["task"]); ok {
		return id, true
	}
	if task, ok := receipt["task"].(map[string]any); ok {
		for _, key := range []string{"id", "taskId"} {
			if id, ok := text(task[key]); ok {
				return id, true
			}
		}
	}
	for _, parent := range []string{"worker", "dispatch"} {
		if obj, ok := receipt[parent].(map[string]any); ok {
			if id, ok := text(obj["taskId"]); ok {
				return id, true
			}
		}
	}
	return "", false
}

func text(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && s != ""
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// jsString is the String() of a build key the file holds, as a launch prints
// it.
func jsString(b *catalog.Build, key string) string {
	return jsconv.String(b.Raw.Value(key))
}
