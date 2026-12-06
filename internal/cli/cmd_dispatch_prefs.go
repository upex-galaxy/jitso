package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/upex-galaxy/jitso/internal/adopt"
	"github.com/upex-galaxy/jitso/internal/catalog"
	"github.com/upex-galaxy/jitso/internal/dispatchprefs"
	"github.com/upex-galaxy/jitso/internal/fail"
	"github.com/upex-galaxy/jitso/internal/project"
	"github.com/upex-galaxy/jitso/internal/version"
)

const dispatchPrefsUsage = `Usage: jitso dispatch-prefs <subcommand> [options]

Manage agent dispatch preferences (preferred harness, model and optional effort
per task tier: conductor, operator, worker, subagent, reviewer).
Precedence: explicit user request > project > global.

Subcommands:
  init   create a starter dispatch-preferences.yaml (--scope global|project)
  show   print effective, global or project preferences (--scope, --json)
  set    update one tier in one command: set <tier> --harness <h> --model <m> [--effort <e>]
  sync   write ~/.agents/DISPATCH-PREFERENCES.md (~120 tokens) and append
         @DISPATCH-PREFERENCES.md to existing global AGENTS.md / CLAUDE.md files

Run "jitso dispatch-prefs <subcommand> --help" for subcommand options.`

const dispatchPrefsInitUsage = `Usage: jitso dispatch-prefs init [--scope global|project] [--force] [--dry-run] [--yes]

Creates a starter dispatch-preferences.yaml:
  global   ~/.jitso/dispatch-preferences.yaml (default)
  project  jitso/dispatch-preferences.yaml in this project

  --scope    global (default) or project
  --force    overwrite an existing dispatch-preferences.yaml (a backup is kept)
  --dry-run  show the changes, write nothing
  --yes      apply without asking (needed when stdin is not a terminal)`

const dispatchPrefsShowUsage = `Usage: jitso dispatch-prefs show [--scope effective|global|project] [--json]

Prints the dispatch preferences and their source.
Precedence: explicit user request > project > global.

  --scope  effective (default), global, or project
  --json   print JSON for scripts and agents`

const dispatchPrefsSetUsage = `Usage: jitso dispatch-prefs set <tier> --harness <harness> --model <model> [--effort <effort>] [--scope global|project]

Sets the preferred harness, model and optional effort for one tier.
Harnesses: claude, codex, antigravity, opencode, pi
Tiers:     conductor, operator, worker, subagent, reviewer
Efforts:   low, medium, high, max (optional)

Model validation is soft: unrecognized models are accepted and written with a
warning on stderr. Only syntactically invalid values (empty, spaces or control
characters) and unknown harnesses are rejected.
List real models per harness: agy models, codex debug models, opencode models,
pi (Claude accepts aliases and full model IDs).

  --harness  harness id (required)
  --model    model id for that harness; unknown models warn instead of failing (required)
  --effort   optional effort level (low, medium, high, max)
  --scope    global (default) or project`

const dispatchPrefsSyncUsage = `Usage: jitso dispatch-prefs sync [--remove] [--dry-run] [--yes]

Generates ~/.agents/DISPATCH-PREFERENCES.md (~120 tokens) from
~/.jitso/dispatch-preferences.yaml and idempotently appends
@DISPATCH-PREFERENCES.md to existing global instruction files
(~/.agents/AGENTS.md, ~/.claude/CLAUDE.md, ~/.codex/AGENTS.md).

Shows every file change and asks before writing unless --yes is passed.

  --remove   remove @DISPATCH-PREFERENCES.md from global files and delete ~/.agents/DISPATCH-PREFERENCES.md
  --dry-run  show the changes, write nothing
  --yes      apply without asking (needed when stdin is not a terminal)`

func init() {
	Register(Command{
		Name:    "dispatch-prefs",
		Summary: "manage agent dispatch preferences across harnesses (init, show, set, sync)",
		Order:   85,
		Run:     runDispatchPrefs,
	})
}

func runDispatchPrefs(ctx *Context, args []string) error {
	if len(args) == 0 {
		return fail.Usage("jitso dispatch-prefs: missing subcommand (init, show, set, sync)\n\n" + dispatchPrefsUsage)
	}
	if args[0] == "--help" || args[0] == "-h" {
		ctx.Println(dispatchPrefsUsage)
		return nil
	}
	switch args[0] {
	case "init":
		return runDispatchPrefsInit(ctx, args[1:])
	case "show":
		return runDispatchPrefsShow(ctx, args[1:])
	case "set":
		return runDispatchPrefsSet(ctx, args[1:])
	case "sync":
		return runDispatchPrefsSync(ctx, args[1:])
	default:
		return fail.Usage(`jitso dispatch-prefs: unknown subcommand "` + args[0] + "\"\n\n" + dispatchPrefsUsage)
	}
}

func runDispatchPrefsInit(ctx *Context, args []string) error {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		ctx.Println(dispatchPrefsInitUsage)
		return nil
	}
	scope := "global"
	var force, dryRun, yes bool
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--help" || a == "-h":
			ctx.Println(dispatchPrefsInitUsage)
			return nil
		case a == "--force":
			force = true
		case a == "--dry-run":
			dryRun = true
		case a == "--yes":
			yes = true
		case a == "--scope":
			if i+1 >= len(args) {
				return fail.Usage("--scope needs a value (global or project)")
			}
			i++
			scope = args[i]
		case strings.HasPrefix(a, "--scope="):
			scope = strings.TrimPrefix(a, "--scope=")
		default:
			return fail.Usage("unknown argument " + quoteArg(a))
		}
	}
	if scope != "global" && scope != "project" {
		return fail.Rejected(`--scope must be global or project`)
	}

	var root, targetPath, displayPath, backupsDir, adoptScope string
	var displayFn func(string) string
	if scope == "global" {
		home := ctx.Home()
		if home == "" {
			return fail.Env("HOME is not set")
		}
		root = home
		targetPath = dispatchprefs.GlobalPath(home)
		displayPath = "~/" + dispatchprefs.GlobalRelPath
		backupsDir = filepath.Join(project.UserDir(home), "backups")
		adoptScope = "user"
		displayFn = func(p string) string {
			if rel, ok := under(home, p); ok {
				return "~/" + rel
			}
			return p
		}
	} else {
		proj, err := ctx.Project()
		if err != nil {
			return err
		}
		root = proj.Primary
		targetPath = dispatchprefs.ProjectPath(proj.Primary)
		displayPath = dispatchprefs.ProjectRelPath
		backupsDir = filepath.Join(proj.StateDir(), "backups")
		adoptScope = "project"
		displayFn = func(p string) string {
			if rel, ok := under(proj.Primary, p); ok {
				return rel
			}
			return p
		}
	}

	old, err := os.ReadFile(targetPath)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail.Envf("could not read %s: %v", displayPath, err)
	}
	if exists && !force {
		return fail.Rejected(displayPath + " already exists (use --force to overwrite, or jitso dispatch-prefs set to update a tier)")
	}

	raw, err := dispatchprefs.Marshal(dispatchprefs.Default())
	if err != nil {
		return fail.Envf("could not encode default dispatch preferences: %v", err)
	}

	var plan adopt.Plan
	c := adopt.Change{Path: targetPath, Display: displayPath, New: raw, Kind: adopt.KindFile}
	if exists {
		c.Old = old
	}
	plan.Add(c)

	plan.Why = "already up to date"
	terminal := ctx.Sys.StdinIsTerminal != nil && ctx.Sys.StdinIsTerminal()
	if err := adopt.Run(adopt.Options{
		Command:    "dispatch-prefs init",
		Scope:      adoptScope,
		Version:    version.Current(),
		Root:       root,
		BackupsDir: backupsDir,
		DryRun:     dryRun,
		Yes:        yes,
		Display:    displayFn,
	}, plan, adopt.Ports{
		Stdin:    ctx.Sys.Stdin,
		Stdout:   ctx.Sys.Stdout,
		Terminal: terminal,
		Now:      ctx.Sys.Now,
		Rand:     ctx.Sys.Rand,
	}); err != nil {
		return err
	}
	if !dryRun {
		ctx.Println(fmt.Sprintf("next: edit %s or run \"jitso dispatch-prefs set <tier> --harness <h> --model <m>\", then \"jitso dispatch-prefs sync\"", displayPath))
	}
	return nil
}

func runDispatchPrefsShow(ctx *Context, args []string) error {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		ctx.Println(dispatchPrefsShowUsage)
		return nil
	}
	scope := "effective"
	asJSON := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--help" || a == "-h":
			ctx.Println(dispatchPrefsShowUsage)
			return nil
		case a == "--json":
			asJSON = true
		case a == "--scope":
			if i+1 >= len(args) {
				return fail.Usage("--scope needs a value (effective, global or project)")
			}
			i++
			scope = args[i]
		case strings.HasPrefix(a, "--scope="):
			scope = strings.TrimPrefix(a, "--scope=")
		default:
			return fail.Usage("unknown argument " + quoteArg(a))
		}
	}
	if scope != "effective" && scope != "global" && scope != "project" {
		return fail.Rejected(`--scope must be effective, global or project`)
	}

	home := ctx.Home()
	extra := knownExtraModels(ctx, home)

	var globalFile, projectFile *dispatchprefs.File
	var globalPath, projectPath string

	if scope == "effective" || scope == "global" {
		if home == "" {
			return fail.Env("HOME is not set")
		}
		globalPath = dispatchprefs.GlobalPath(home)
		f, warns, err := loadPrefsIfExists(globalPath, "~/"+dispatchprefs.GlobalRelPath, extra)
		if err != nil {
			return err
		}
		for _, w := range warns {
			ctx.Warn("jitso: warning: " + w)
		}
		globalFile = f
	}
	if scope == "effective" || scope == "project" {
		proj, projErr := ctx.Project()
		if projErr != nil {
			if scope == "project" {
				return projErr
			}
		} else {
			projectPath = dispatchprefs.ProjectPath(proj.Primary)
			f, warns, err := loadPrefsIfExists(projectPath, dispatchprefs.ProjectRelPath, extra)
			if err != nil {
				return err
			}
			for _, w := range warns {
				ctx.Warn("jitso: warning: " + w)
			}
			projectFile = f
		}
	}

	entries := dispatchprefs.Merge(globalFile, projectFile)
	if asJSON {
		payload := struct {
			Scope       string                        `json:"scope"`
			Precedence  string                        `json:"precedence"`
			GlobalPath  string                        `json:"global_path,omitempty"`
			ProjectPath string                        `json:"project_path,omitempty"`
			Tiers       []dispatchprefs.ResolvedEntry `json:"tiers"`
		}{
			Scope:       scope,
			Precedence:  "user > project > global",
			GlobalPath:  globalPath,
			ProjectPath: projectPath,
			Tiers:       entries,
		}
		if payload.Tiers == nil {
			payload.Tiers = []dispatchprefs.ResolvedEntry{}
		}
		out, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return fail.Envf("could not encode JSON: %v", err)
		}
		ctx.Println(string(out))
		return nil
	}

	if len(entries) == 0 {
		ctx.Println(`no dispatch preferences configured (run "jitso dispatch-prefs init")`)
		return nil
	}
	ctx.Println("Agent dispatch preferences (precedence: user > project > global)")
	for _, e := range entries {
		effort := ""
		if e.Effort != "" {
			effort = "  effort=" + e.Effort
		}
		ctx.Println(fmt.Sprintf("  %-10s %-12s %s%s  [%s]", e.Tier, e.Harness, e.Model, effort, e.Source))
	}
	return nil
}

func runDispatchPrefsSet(ctx *Context, args []string) error {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		ctx.Println(dispatchPrefsSetUsage)
		return nil
	}
	var tier, harnessName, model, effort string
	scope := "global"
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--help" || a == "-h":
			ctx.Println(dispatchPrefsSetUsage)
			return nil
		case a == "--harness":
			if i+1 >= len(args) {
				return fail.Usage("--harness needs a value")
			}
			i++
			harnessName = args[i]
		case strings.HasPrefix(a, "--harness="):
			harnessName = strings.TrimPrefix(a, "--harness=")
		case a == "--model":
			if i+1 >= len(args) {
				return fail.Usage("--model needs a value")
			}
			i++
			model = args[i]
		case strings.HasPrefix(a, "--model="):
			model = strings.TrimPrefix(a, "--model=")
		case a == "--effort":
			if i+1 >= len(args) {
				return fail.Usage("--effort needs a value")
			}
			i++
			effort = args[i]
		case strings.HasPrefix(a, "--effort="):
			effort = strings.TrimPrefix(a, "--effort=")
		case a == "--scope":
			if i+1 >= len(args) {
				return fail.Usage("--scope needs a value (global or project)")
			}
			i++
			scope = args[i]
		case strings.HasPrefix(a, "--scope="):
			scope = strings.TrimPrefix(a, "--scope=")
		case strings.HasPrefix(a, "-"):
			return fail.Usage("unknown flag " + quoteArg(a))
		case tier == "":
			tier = a
		default:
			return fail.Usage("unexpected argument " + quoteArg(a))
		}
	}
	if tier == "" {
		return fail.Rejected("tier is required (expected one of: " + strings.Join(dispatchprefs.Tiers, ", ") + ")")
	}
	if scope != "global" && scope != "project" {
		return fail.Rejected("--scope must be global or project")
	}

	home := ctx.Home()
	extra := knownExtraModels(ctx, home)
	entry := dispatchprefs.Entry{Harness: harnessName, Model: model, Effort: effort}
	warn, err := dispatchprefs.ValidateEntry(tier, entry, extra)
	if err != nil {
		return fail.Rejected(err.Error())
	}

	var targetPath, displayPath string
	if scope == "global" {
		if home == "" {
			return fail.Env("HOME is not set")
		}
		targetPath = dispatchprefs.GlobalPath(home)
		displayPath = "~/" + dispatchprefs.GlobalRelPath
	} else {
		proj, err := ctx.Project()
		if err != nil {
			return err
		}
		targetPath = dispatchprefs.ProjectPath(proj.Primary)
		displayPath = dispatchprefs.ProjectRelPath
	}

	existing, _, err := loadPrefsIfExists(targetPath, displayPath, extra)
	if err != nil {
		return err
	}
	var doc dispatchprefs.File
	if existing != nil {
		doc = *existing
	} else {
		doc = dispatchprefs.File{
			Version: dispatchprefs.SchemaVersion,
			Tiers:   map[string]dispatchprefs.Entry{},
		}
	}
	doc.Tiers[tier] = entry

	raw, err := dispatchprefs.Marshal(doc)
	if err != nil {
		return fail.Envf("could not encode dispatch preferences: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return fail.Envf("could not create %s: %v", filepath.Dir(targetPath), err)
	}
	if err := os.WriteFile(targetPath, raw, 0o644); err != nil {
		return fail.Envf("could not write %s: %v", displayPath, err)
	}

	if warn != "" {
		ctx.Warn("jitso: warning: " + warn)
	}

	if effort != "" {
		ctx.Println(fmt.Sprintf("updated %s: %s -> %s / %s (effort: %s)", displayPath, tier, harnessName, model, effort))
	} else {
		ctx.Println(fmt.Sprintf("updated %s: %s -> %s / %s", displayPath, tier, harnessName, model))
	}
	if scope == "global" {
		ctx.Println(`next: run "jitso dispatch-prefs sync" to update ~/.agents/DISPATCH-PREFERENCES.md`)
	}
	return nil
}

func runDispatchPrefsSync(ctx *Context, args []string) error {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		ctx.Println(dispatchPrefsSyncUsage)
		return nil
	}
	flags, rest, err := ParseFlags(args, FlagRemove|FlagDryRun|FlagYes)
	if err != nil {
		return err
	}
	if err := RejectExtra(rest); err != nil {
		return err
	}

	home := ctx.Home()
	if home == "" {
		return fail.Env("HOME is not set")
	}

	summaryPath := dispatchprefs.SummaryPath(home)
	summaryDisplay := "~/" + dispatchprefs.SummaryRelPath
	var plan adopt.Plan

	if flags.Remove {
		oldSummary, err := os.ReadFile(summaryPath)
		if err == nil {
			plan.Add(adopt.Change{
				Path:    summaryPath,
				Display: summaryDisplay,
				Old:     oldSummary,
				Kind:    adopt.KindDelete,
			})
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fail.Envf("could not read %s: %v", summaryDisplay, err)
		}
	} else {
		extra := knownExtraModels(ctx, home)
		globalPath := dispatchprefs.GlobalPath(home)
		globalDisplay := "~/" + dispatchprefs.GlobalRelPath
		globalFile, warns, err := loadPrefsIfExists(globalPath, globalDisplay, extra)
		if err != nil {
			return err
		}
		for _, w := range warns {
			ctx.Warn("jitso: warning: " + w)
		}
		if globalFile == nil {
			return fail.Rejected(globalDisplay + ` does not exist (run "jitso dispatch-prefs init" or "jitso dispatch-prefs set" first)`)
		}
		rendered := []byte(dispatchprefs.RenderSummary(*globalFile))
		oldSummary, err := os.ReadFile(summaryPath)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fail.Envf("could not read %s: %v", summaryDisplay, err)
		}
		c := adopt.Change{
			Path:    summaryPath,
			Display: summaryDisplay,
			New:     rendered,
			Kind:    adopt.KindFile,
		}
		if err == nil {
			c.Old = oldSummary
		}
		plan.Add(c)
	}

	targets, notes, err := dispatchprefs.GlobalInstructionTargets(home, ctx.Getenv("CODEX_HOME"))
	if err != nil {
		return fail.Env(err.Error())
	}
	plan.Notes = append(plan.Notes, notes...)

	for _, t := range targets {
		var next []byte
		var changed bool
		if flags.Remove {
			next, changed = dispatchprefs.RemoveImport(t.Old)
		} else {
			next, changed = dispatchprefs.AddImport(t.Old)
		}
		if !changed {
			continue
		}
		plan.Add(adopt.Change{
			Path:    t.Path,
			Display: t.Display,
			Old:     t.Old,
			New:     next,
			Kind:    adopt.KindFile,
		})
	}

	plan.Why = "dispatch preferences summary and global imports are up to date"
	if flags.Remove {
		plan.Why = "no dispatch preferences summary or global import to remove"
	}
	terminal := ctx.Sys.StdinIsTerminal != nil && ctx.Sys.StdinIsTerminal()
	return adopt.Run(adopt.Options{
		Command:    "dispatch-prefs sync",
		Scope:      "user",
		Version:    version.Current(),
		Root:       home,
		BackupsDir: filepath.Join(project.UserDir(home), "backups"),
		DryRun:     flags.DryRun,
		Yes:        flags.Yes,
		Display: func(p string) string {
			if rel, ok := under(home, p); ok {
				return "~/" + rel
			}
			return p
		},
	}, plan, adopt.Ports{
		Stdin:    ctx.Sys.Stdin,
		Stdout:   ctx.Sys.Stdout,
		Terminal: terminal,
		Now:      ctx.Sys.Now,
		Rand:     ctx.Sys.Rand,
	})
}

func loadPrefsIfExists(path, display string, extraModels []string) (*dispatchprefs.File, []string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, fail.Envf("could not read %s: %v", display, err)
	}
	f, warns, err := dispatchprefs.Parse(data, extraModels)
	if err != nil {
		return nil, nil, fail.Envf("%s is invalid: %v", display, err)
	}
	return &f, warns, nil
}

// knownExtraModels collects any additional model identifiers configured in the
// current project's jitso/jitso.yaml allowlist or ~/.jitso/jitso.yaml prices.
func knownExtraModels(ctx *Context, home string) []string {
	var extra []string
	if prices, err := catalog.LoadPrices(home); err == nil {
		for m := range prices.Owner {
			extra = append(extra, m)
		}
	}
	if proj, err := ctx.Project(); err == nil {
		if cfg, err := catalog.LoadConfig(os.DirFS(proj.Primary)); err == nil && !catalog.Open(cfg.Models) {
			for _, m := range cfg.Models {
				if !slices.Contains(extra, m) {
					extra = append(extra, m)
				}
			}
		}
	}
	return extra
}

func quoteArg(s string) string {
	return `"` + s + `"`
}
