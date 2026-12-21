// Package launch is `jitso launch`: parse and check the arguments, resolve
// the build, check the brief, print the card, and for a real launch write the
// launch folder, open the Orca terminal, answer the trust dialog, adopt the
// worker in fleet mode and append the launch event.
//
// Exit codes come from the errors it returns (package fail): 2 for a
// rejection, 3 for an Orca or environment error. A launch that fails before
// its registry line removes its own launch folder.
package launch

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/upex-galaxy/jitso/internal/brief"
	"github.com/upex-galaxy/jitso/internal/fail"
	"github.com/upex-galaxy/jitso/internal/profile"
	"github.com/upex-galaxy/jitso/internal/shell"
)

// The launch modes. No other value exists, on the command line or in the
// registry.
const (
	ModeDirect = "direct"
	ModeFleet  = "fleet"
)

// Args are the parsed arguments of `jitso launch`. An optional value is nil
// when its flag was not given, which is not the same as an empty value: an
// empty --run is given and fails its allowlist.
type Args struct {
	Build string
	Brief string
	// Mode is direct or fleet.
	Mode string
	Run  *string
	Task *string
	// Item is the --item value: the Orca item of the bot that starts the
	// worker, forwarded to `orchestration worker-start --item` (fleet only).
	Item     *string
	Parent   *string
	Worktree *string
	// Repo is the --repo path: the launch goes into that repository.
	Repo *string
	// Name is the --name session name; without it the build id names the
	// session (SessionName).
	Name *string
	// MCPExclude are the --mcp-exclude values, in order, as given.
	MCPExclude []string
	Fields     profile.Fields
	// BriefLanguage is en (default), es or any.
	BriefLanguage string
	DryRun        bool
	// Cloud launches the session as a Claude Code cloud session (--cloud);
	// AllowUnpushed lets it go from the last pushed commit of an unpushed
	// branch (--allow-unpushed, only with --cloud).
	Cloud         bool
	AllowUnpushed bool
	// CloudEnv is the --cloud-env value, the Claude Code cloud environment
	// the session runs in (only with --cloud); nil when not given.
	CloudEnv *string
}

// CloudEnvPattern is what an environment id looks like.
var CloudEnvPattern = regexp.MustCompile(`^env_[A-Za-z0-9]+$`)

// valueFlags are the flags that take the next word as their value. A word
// that starts with -- is never a value: the flag is missing its value
// (defect N-26).
var valueFlags = []string{"build", "brief", "mode", "run", "task", "item", "parent", "worktree", "repo", "name", "mcp-exclude", "field", "brief-language", "cloud-env"}

// Parse reads the words after `launch`. It rejects an unknown word, a flag
// without a value (none left, or the next word starts with --), a malformed --field, a missing --build or --brief, a bad
// --brief-language and a --mode other than direct or fleet, in that order.
// A later value of a flag replaces an earlier one; --mcp-exclude and --field
// accumulate.
func Parse(argv []string) (Args, error) {
	a := Args{}
	values := map[string]string{}
	for i := 0; i < len(argv); i++ {
		flag := argv[i]
		if flag == "--dry-run" {
			a.DryRun = true
			continue
		}
		if flag == "--cloud" {
			a.Cloud = true
			continue
		}
		if flag == "--allow-unpushed" {
			a.AllowUnpushed = true
			continue
		}
		name := ""
		if strings.HasPrefix(flag, "--") {
			name = flag[2:]
		}
		if !slices.Contains(valueFlags, name) {
			return Args{}, fail.UnknownArgument(flag)
		}
		if i+1 >= len(argv) || strings.HasPrefix(argv[i+1], "--") {
			return Args{}, fail.Rejected("--" + name + " needs a value")
		}
		i++
		value := argv[i]
		switch name {
		case "mcp-exclude":
			a.MCPExclude = append(a.MCPExclude, value)
		case "field":
			at := strings.Index(value, "=")
			if at < 1 {
				return Args{}, fail.Rejected("--field must look like name=value")
			}
			a.Fields.Set(value[:at], value[at+1:])
		default:
			values[name] = value
		}
	}
	var ok bool
	if a.Build, ok = values["build"]; !ok {
		return Args{}, fail.Rejected("--build is required")
	}
	if a.Brief, ok = values["brief"]; !ok {
		return Args{}, fail.Rejected("--brief is required")
	}
	a.BriefLanguage = brief.LanguageEnglish
	if lang, given := values["brief-language"]; given {
		a.BriefLanguage = lang
	}
	switch a.BriefLanguage {
	case brief.LanguageEnglish, brief.LanguageSpanish, brief.LanguageAny:
	default:
		return Args{}, fail.Rejected("--brief-language must be en, es or any")
	}
	if a.Mode = values["mode"]; a.Mode != ModeDirect && a.Mode != ModeFleet {
		return Args{}, fail.Rejected("--mode must be direct or fleet")
	}
	a.Run, a.Task, a.Parent, a.Worktree = optional(values, "run"), optional(values, "task"), optional(values, "parent"), optional(values, "worktree")
	a.Repo, a.Name = optional(values, "repo"), optional(values, "name")
	a.CloudEnv = optional(values, "cloud-env")
	a.Item = optional(values, "item")
	return a, nil
}

func optional(values map[string]string, name string) *string {
	if v, ok := values[name]; ok {
		return &v
	}
	return nil
}

// Check runs the launcher field allowlists on every value a model controls
// besides the brief (build, run, task, parent, worktree, repo, name, each
// mcp-exclude, in that order), then, in fleet mode, requires --run and rejects
// --task (JITSO creates the Task). It needs no project, so it runs before
// anything is read.
func (a Args) Check() error {
	type field struct {
		name  string
		value *string
	}
	checks := []field{{"build", &a.Build}, {"run", a.Run}, {"task", a.Task}, {"parent", a.Parent}, {"worktree", a.Worktree}, {"repo", a.Repo}, {"name", a.Name}}
	for i := range a.MCPExclude {
		checks = append(checks, field{"mcp-exclude", &a.MCPExclude[i]})
	}
	for _, c := range checks {
		if c.value == nil {
			continue
		}
		if reason := shell.CheckLaunchField(c.name, *c.value); reason != "" {
			return fail.Rejected(reason)
		}
	}
	if a.Item != nil {
		if n, err := strconv.Atoi(*a.Item); err != nil || n < 1 || strconv.Itoa(n) != *a.Item {
			return fail.Rejected("--item must be a positive whole number")
		}
		if a.Mode != ModeFleet {
			return fail.Rejected("--item needs --mode fleet: only a fleet launch calls orchestration worker-start")
		}
	}
	if a.AllowUnpushed && !a.Cloud {
		return fail.Rejected("--allow-unpushed needs --cloud")
	}
	if a.CloudEnv != nil {
		if !a.Cloud {
			return fail.Rejected("--cloud-env needs --cloud")
		}
		if !CloudEnvPattern.MatchString(*a.CloudEnv) {
			return fail.Rejected("--cloud-env must look like env_<id>")
		}
	}
	if a.Cloud {
		if a.Mode == ModeFleet {
			return fail.Rejected("--cloud launches only in direct mode: a fleet worker needs an Orca terminal")
		}
		if a.Run != nil || a.Task != nil {
			return fail.Rejected("--cloud does not take --run or --task")
		}
	}
	if a.Mode == ModeFleet {
		if a.Task != nil {
			return fail.Rejected("--task is not accepted in fleet mode: JITSO creates the Task from the brief")
		}
		if a.Run == nil {
			return fail.Rejected("fleet mode requires --run")
		}
	}
	return nil
}
