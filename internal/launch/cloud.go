package launch

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/upex-galaxy/jitso/internal/brief"
	"github.com/upex-galaxy/jitso/internal/card"
	"github.com/upex-galaxy/jitso/internal/catalog"
	"github.com/upex-galaxy/jitso/internal/fail"
	"github.com/upex-galaxy/jitso/internal/harness/claude"
	"github.com/upex-galaxy/jitso/internal/profile"
	"github.com/upex-galaxy/jitso/internal/registry"
	"github.com/upex-galaxy/jitso/internal/shell"
)

// CloudURLTimeoutEnv names the variable that sets how many seconds a cloud
// launch waits for the session url to show on the terminal screen.
const CloudURLTimeoutEnv = "JITSO_CLOUD_URL_TIMEOUT_S"

// DefaultCloudURLTimeout is how long a cloud launch waits for the url.
const DefaultCloudURLTimeout = 90 * time.Second

// CloudCommand is what the card names as its launch line: a cloud session
// starts no further session of its own.
const CloudCommand = "none (cloud session)"

var (
	// cloudURL is the address claude --cloud prints for the session it created.
	cloudURL = regexp.MustCompile(`https://claude\.ai/code/((?:session|cse)_[A-Za-z0-9]+)`)
	// cloudBranchMissing is the line it prints when the branch is not on GitHub.
	cloudBranchMissing = regexp.MustCompile(`Branch .* is not on GitHub`)
	// urlCredentials is the user:password part of a remote url.
	urlCredentials = regexp.MustCompile(`//[^/@\s]+@`)
)

// GitRunner runs git with args in dir and returns its standard output.
type GitRunner func(dir string, args ...string) (string, error)

// execGit is the real GitRunner: git, never prompting, 30 seconds to answer.
func execGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if ee, ok := err.(*exec.ExitError); ok {
			exit = ee
		}
		if exit != nil && len(exit.Stderr) > 0 {
			return strings.TrimSpace(string(out)), fmt.Errorf("%s", strings.TrimSpace(string(exit.Stderr)))
		}
		return strings.TrimSpace(string(out)), err
	}
	return strings.TrimSpace(string(out)), nil
}

// cloudGit is what the preflight learned about the folder the cloud session
// would clone.
type cloudGit struct {
	Branch string
	Remote string
	// Commit is the commit the remote holds for the branch, "" when it has
	// none. Unpushed is true when the local branch differs from it and
	// --allow-unpushed let the launch go.
	Commit   string
	Unpushed bool
}

// cloudPreflight checks, in dir (the folder the session would clone), that the
// cloud session will run the code that is there: a branch is checked out, its
// remote is on GitHub (anything else is uploaded as a bundle of the whole
// history), and the remote holds the local commit. It never pushes. Changes to
// tracked files come back as a warning. allow turns the refusal of an unpushed
// branch into a launch from the last pushed commit.
func cloudPreflight(dir string, allow bool, git GitRunner) (cloudGit, []string, error) {
	var g cloudGit
	branch, err := git(dir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || branch == "" {
		return g, nil, fail.Envf("--cloud needs a branch: %s is on a detached HEAD; check out a branch, push it and launch again", dir)
	}
	g.Branch = branch
	g.Remote, _ = git(dir, "config", "--get", "branch."+branch+".remote")
	if g.Remote == "" || g.Remote == "." {
		g.Remote = ""
		if remotes, _ := git(dir, "remote"); remotes != "" {
			g.Remote = strings.Fields(remotes)[0]
			for _, r := range strings.Fields(remotes) {
				if r == "origin" {
					g.Remote = "origin"
				}
			}
		}
	}
	if g.Remote == "" {
		return g, nil, fail.Envf("--cloud needs a GitHub remote: %s has no remote; %s", dir, bundleReason)
	}
	configured, _ := git(dir, "config", "--get", "remote."+g.Remote+".url")
	effective, _ := git(dir, "remote", "get-url", g.Remote)
	if !strings.Contains(configured, "github.com") && !strings.Contains(effective, "github.com") {
		shown := configured
		if shown == "" {
			shown = effective
		}
		return g, nil, fail.Envf("--cloud needs a GitHub remote: %s of %s is %s; %s", g.Remote, dir, urlCredentials.ReplaceAllString(shown, "//"), bundleReason)
	}
	head, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		return g, nil, fail.Envf("--cloud needs a commit: %s has none (%v)", dir, err)
	}
	listing, err := git(dir, "ls-remote", g.Remote, "refs/heads/"+branch)
	if err != nil {
		return g, nil, fail.Envf("could not ask %s which commit of %s it holds: %v", g.Remote, branch, err)
	}
	if fields := strings.Fields(listing); len(fields) > 0 {
		g.Commit = fields[0]
	}
	if g.Commit != head {
		remote := "none"
		if g.Commit != "" {
			remote = short(g.Commit)
		}
		if !allow {
			return g, nil, fail.Envf("--cloud: branch %q is not pushed (local %s, %s %s): the cloud session clones the pushed commit, not this folder, so it would run older code. Push it (git push -u %s %s), or pass --allow-unpushed to launch from the last pushed commit. JITSO never pushes.", branch, short(head), "remote", remote, g.Remote, branch)
		}
		g.Unpushed = true
	}
	var warnings []string
	if status, _ := git(dir, "status", "--porcelain", "--untracked-files=no"); status != "" {
		n := len(strings.Split(status, "\n"))
		if n == 1 {
			warnings = append(warnings, "jitso: warning: 1 tracked file has uncommitted changes; it is not in the cloud session")
		} else {
			warnings = append(warnings, fmt.Sprintf("jitso: warning: %d tracked files have uncommitted changes; they are not in the cloud session", n))
		}
	}
	return g, warnings, nil
}

const bundleReason = "the cloud clones from GitHub, and a repository without one is uploaded as a bundle of its whole history, which JITSO does not launch"

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// cloudProblems are what a cloud session cannot honor in a build, one text per
// problem, "" for a build that can run there. A user skill that a project
// skill shadows travels nothing, so it is no problem.
func cloudProblems(b *catalog.Build) []string {
	var out []string
	for _, item := range b.SkillsFirst {
		if _, ok := catalog.UserName(item); ok && !b.ShadowedSkill(item) {
			out = append(out, `user skill "`+item+`" lives on this machine`)
		}
	}
	for _, item := range b.MCP {
		if _, ok := catalog.UserName(item); ok {
			out = append(out, `user mcp server "`+item+`" lives on this machine`)
		}
	}
	if len(b.Subagents) > 0 {
		out = append(out, "subagents reach claude through a flag the cloud drops")
	}
	if b.ToolsSet {
		out = append(out, "tools reach claude through a flag the cloud drops")
	}
	if b.AgentsMD == "exclude" {
		out = append(out, "agents_md: exclude reaches claude through a variable the cloud drops")
	}
	return out
}

// cloudNotes are the lines printed after the card of a cloud launch.
func cloudNotes(g cloudGit, env cloudEnv) []string {
	notes := []string{"cloud: model and effort are passed to the cloud session (the effort is not verified there); settings, user skills, the pkg folder and mcp.json stay on this machine"}
	if env.ID != "" {
		notes = append(notes, "cloud: environment "+env.ID+" (from "+env.Source+")")
	}
	if g.Unpushed {
		if g.Commit != "" {
			notes = append(notes, "cloud: --allow-unpushed: the session starts from the last pushed commit "+short(g.Commit)+" of "+g.Branch+", not from your local commits")
		} else {
			notes = append(notes, "cloud: --allow-unpushed: the session starts from the default branch of the remote, not from branch "+g.Branch)
		}
	}
	return notes
}

// cloudEnv is the Claude Code cloud environment a launch asked for: the id and
// where it came from (cloudEnvFlag or cloudEnvConfig); ID is "" for none.
type cloudEnv struct{ ID, Source string }

const (
	cloudEnvFlag   = "--cloud-env"
	cloudEnvConfig = "cloud_environments in ~/.jitso/jitso.yaml"
)

// resolveCloudEnv is the environment of a cloud launch of the repository whose
// primary checkout is primary: the flag, else the owner's default for that
// repository, else none. The owner's block is read, and so checked, even when
// the flag wins.
func resolveCloudEnv(a Args, home, primary string) (cloudEnv, error) {
	defaults, err := catalog.LoadCloudEnvironments(home)
	if err != nil {
		return cloudEnv{}, err
	}
	if a.CloudEnv != nil {
		return cloudEnv{*a.CloudEnv, cloudEnvFlag}, nil
	}
	if id, ok := defaults[filepath.Clean(primary)]; ok {
		return cloudEnv{id, cloudEnvConfig}, nil
	}
	return cloudEnv{}, nil
}

// cloudMCPWarnings are the warnings of the servers a cloud build names.
func cloudMCPWarnings(mcp []string, url string) []string {
	var out, connectors []string
	for _, name := range mcp {
		if connector, ok := catalog.CloudName(name); ok {
			connectors = append(connectors, connector)
		} else if !catalog.IsScoped(name) {
			out = append(out, "jitso: warning: MCP server "+name+" reaches the cloud session only through a committed .mcp.json, and a stdio server needs its binary in the cloud environment")
		}
	}
	if len(connectors) > 0 {
		wake := url
		if wake == "" {
			wake = "<url>"
		}
		noun, verb := "connector", "attaches"
		if len(connectors) > 1 {
			noun, verb = "connectors", "attach"
		}
		out = append(out, "jitso: warning: the claude.ai "+noun+" "+strings.Join(connectors, ", ")+" "+verb+" to a cloud session only after a message is typed at claude.ai/code (claude-cloud's wake.sh "+wake+" does it)")
	}
	return out
}

// cloudURLWait is how long to wait for the session url: JITSO_CLOUD_URL_TIMEOUT_S
// seconds when it holds a whole number above zero, else the default.
func cloudURLWait(lookup func(string) (string, bool)) time.Duration {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	if v, ok := lookup(CloudURLTimeoutEnv); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return DefaultCloudURLTimeout
}

// awaitCloudURL reads the terminal's screen until the session url shows, for
// at most timeout. branchMissing is true when claude said the branch is not on
// GitHub. found is false when the time ran out.
func awaitCloudURL(o Orca, handle string, timeout time.Duration, sleep func(time.Duration)) (url, id string, branchMissing, found bool) {
	step := min(max(timeout/10, 50*time.Millisecond), time.Second)
	for waited := time.Duration(0); ; waited += step {
		if screen, err := o.ReadScreen(handle); err == nil {
			branchMissing = branchMissing || cloudBranchMissing.MatchString(screen)
			if m := cloudURL.FindStringSubmatch(screen); m != nil {
				return m[0], m[1], branchMissing, true
			}
		}
		if waited >= timeout {
			return "", "", branchMissing, false
		}
		sleep(step)
	}
}

// runCloud is Run for a cloud launch: the checks that need the build, the git
// preflight (a dry run too), the card, and for a real launch executeCloud.
func runCloud(a Args, d Deps, p profile.Profile) error {
	b := p.Build
	if b.Harness != (claude.Adapter{}).ID() {
		return fail.Rejectedf(`--cloud needs a build that runs in Claude Code: build "%s" has harness %s`, b.ID, b.Harness)
	}
	if problems := ModelProblems(b, b.Harness); len(problems) > 0 {
		return fail.Rejected(strings.Join(problems, "; "))
	}
	if problems := cloudProblems(b); len(problems) > 0 {
		return fail.Rejectedf(`--cloud cannot carry build "%s": %s`, b.ID, strings.Join(problems, "; "))
	}
	target := d.target()
	env, err := resolveCloudEnv(a, d.Home, target.Primary)
	if err != nil {
		return err
	}
	git := d.Git
	if git == nil {
		git = execGit
	}
	facts, gitWarnings, err := cloudPreflight(target.Checkout, a.AllowUnpushed, git)
	if err != nil {
		return err
	}
	mcp := MCPAfterExclude(p.MCP, a.MCPExclude)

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
	base := b.ID
	if a.Name != nil {
		base = *a.Name
	}
	name := SessionName(base, id, launches)
	shown := Card(id, name, a.Mode, p, mcp, CloudCommand)
	shown.Permission = "auto"
	if target.Cross {
		shown.Target, shown.Home = target.Primary, d.Root.Primary
	}
	cardText := card.Render(shown)
	for _, u := range UnknownExcludes(p.MCP, a.MCPExclude) {
		hint := ""
		if u.Hint != "" {
			hint = ` (did you mean "` + u.Hint + `"?)`
		}
		d.Warn("jitso: warning: --mcp-exclude \"" + u.Name + "\" is not an MCP server of build " + b.ID + hint + "; nothing excluded")
	}
	for _, w := range gitWarnings {
		d.Warn(w)
	}
	asked := false
	if target.Cross {
		if asked, err = checkTarget(a, d, target); err != nil {
			return err
		}
	}
	notes := cloudNotes(facts, env)
	if a.DryRun {
		for _, w := range cloudMCPWarnings(mcp, "") {
			d.Warn(w)
		}
		d.Out(cardText)
		for _, n := range notes {
			d.Out(n)
		}
		if asked {
			d.Out(DryRunAskedLine)
		} else {
			d.Out(DryRunLine)
		}
		return nil
	}
	return executeCloud(cloudLaunch{args: a, profile: p, mcp: mcp, briefText: briefText, id: id, name: name, card: cardText, lineage: lineage, git: facts, notes: notes, env: env}, d)
}

type cloudLaunch struct {
	args      Args
	profile   profile.Profile
	mcp       []string
	briefText string
	id, name  string
	card      string
	lineage   Lineage
	git       cloudGit
	notes     []string
	env       cloudEnv
}

// executeCloud writes the launch folder (brief.md, card.txt, run.sh), starts
// run.sh in an Orca terminal, which only gives claude --cloud the terminal it
// needs to create the session, reads the session url off its screen, closes
// the terminal and registers the launch. The folder is removed when anything
// fails before the registry line. A url that never shows is not a failure: the
// session may exist, so the launch is registered with a null id and a warning.
func executeCloud(c cloudLaunch, d Deps) (err error) {
	target := d.target()
	policy := policyOf(target, d.TrustExtra)
	selector := openSelector(c.args, d.Root, target)
	if why := policy.Precheck(deref(c.args.Worktree)); why != "" {
		return fail.Rejected(why)
	}
	launches := filepath.Join(d.Root.StateDir(), "launches")
	if err := os.MkdirAll(launches, 0o755); err != nil {
		return err
	}
	dir := filepath.Join(launches, c.id)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	registered := false
	defer func() {
		if !registered {
			os.RemoveAll(dir)
		}
	}()

	b := c.profile.Build
	briefFile := filepath.Join(dir, FileBrief)
	argv := claude.CloudArgv(c.profile.Model, c.profile.Effort, c.env.ID)
	script, err := shell.RunScriptCat(nil, argv, briefFile)
	if err != nil {
		return err
	}
	title, err := shell.TerminalTitle(c.name, c.id)
	if err != nil {
		return err
	}
	rules := card.RulesCloud(c.id, b.Budget.Set)
	runSh := filepath.Join(dir, FileRunSh)
	for _, w := range []struct{ path, text string }{
		{briefFile, BriefFile(c.card, SessionSkillNames(b.SkillsFirst), c.briefText, FieldsBlock(c.profile.Fields), rules)},
		{filepath.Join(dir, FileCard), c.card + "\n"},
		{runSh, script},
	} {
		if err := os.WriteFile(w.path, []byte(w.text), 0o644); err != nil {
			return err
		}
	}
	if err := os.Chmod(runSh, 0o755); err != nil {
		return err
	}
	command, err := shell.CommandFor(runSh)
	if err != nil {
		return err
	}
	term, err := d.Orca.CreateTerminal(selector, title, command)
	if err != nil {
		return err
	}
	if why := policy.Place(term.WorktreePath, deref(c.args.Worktree)); why != "" {
		_ = d.Orca.CloseTerminal(term.Handle)
		return fail.Rejected(why)
	}
	url, sessionID, branchMissing, found := awaitCloudURL(d.Orca, term.Handle, cloudURLWait(d.LookupEnv), d.Sleep)
	if err := d.Orca.CloseTerminal(term.Handle); err != nil {
		d.Warn("jitso: warning: could not close terminal " + term.Handle + ": " + err.Error())
	}

	cloud := &registry.Cloud{Branch: c.git.Branch, Unpushed: c.git.Unpushed}
	if found {
		cloud.SessionID, cloud.URL = &sessionID, &url
	}
	if c.git.Commit != "" && !branchMissing {
		commit := c.git.Commit
		cloud.Commit = &commit
	}
	repoPath, home := "", ""
	if target.Cross {
		repoPath, home = target.Primary, d.Root.Primary
	}
	event := Event(EventInput{
		ID: c.id, Name: c.name, Args: c.args, Profile: c.profile, MCP: c.mcp, Lineage: c.lineage,
		Repo: filepath.Base(target.Primary), RepoPath: repoPath, Home: home, Harness: "claude", Argv: argv,
		BriefPath: briefFile, BriefText: c.briefText, SessionID: sessionID, Cwd: term.WorktreePath,
		Title: title, Now: d.Now(), Cloud: cloud, CloudEnvironment: c.env.ID,
	})
	if err := d.Registry.Append(event); err != nil {
		return err
	}
	registered = true

	d.Out(c.card)
	for _, n := range c.notes {
		d.Out(n)
	}
	switch {
	case found:
		d.Out("cloud session: " + url)
	default:
		d.Warn("jitso: warning: no cloud session url appeared within " + strconv.Itoa(int(cloudURLWait(d.LookupEnv)/time.Second)) + " s; the launch is registered with a null session id. Check claude.ai/code before launching again: a session may exist")
	}
	if branchMissing {
		d.Warn("jitso: warning: claude said branch " + c.git.Branch + " is not on GitHub; the session started from an older commit or the default branch")
	}
	for _, w := range cloudMCPWarnings(c.mcp, url) {
		d.Warn(w)
	}
	return nil
}
