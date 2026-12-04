package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/upex-galaxy/jitso/internal/card"
	"github.com/upex-galaxy/jitso/internal/catalog"
	"github.com/upex-galaxy/jitso/internal/harness"
	"github.com/upex-galaxy/jitso/internal/jsconv"
	"github.com/upex-galaxy/jitso/internal/jsonx"
	"github.com/upex-galaxy/jitso/internal/profile"
	"github.com/upex-galaxy/jitso/internal/registry"
	"github.com/upex-galaxy/jitso/internal/trust"
)

// IdleTimeoutMS is how long a new terminal may take to reach readiness.
const IdleTimeoutMS = 90_000

// DryRunLine is the line a dry run prints after the card, and DryRunAskedLine
// the one of a launch into another repository, which asks Orca whether it has
// that repository registered.
const (
	DryRunLine      = "dry run: nothing was written and Orca was not called"
	DryRunAskedLine = "dry run: nothing was written; Orca was only asked for its repository list"
)

// The files of a launch folder, .jitso/launches/<id>/.
const (
	FileBrief = "brief.md"
	FileMCP   = "mcp.json"
	FileRunSh = "run.sh"
	// LaunchIDEnv is the variable run.sh exports with the launch id.
	LaunchIDEnv = "JITSO_LAUNCH_ID"
	FileCard    = "card.txt"
)

// ID is a launch id, L<yyyymmdd>T<hhmmss>-<4 hex>, from the UTC time and two
// random bytes.
func ID(now time.Time, random [2]byte) string {
	return "L" + now.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(random[:])
}

// MaxNameBytes is the longest session name (the --name allowlist of package
// shell, whose characters are all one byte).
const MaxNameBytes = 64

// SessionName is the name of the session of launch id: base (--name, else the
// build id), or, when a launch with no end event already has base, base, "-"
// and the four hex characters that end id, with base cut so that the result
// still fits MaxNameBytes. A launch line without a name holds none.
func SessionName(base, id string, launches []registry.Launch) string {
	for _, l := range launches {
		if name, _ := l.Launch.String("name"); name != base || l.Ended() {
			continue
		}
		suffix := id[strings.LastIndexByte(id, '-'):]
		return base[:min(len(base), MaxNameBytes-len(suffix))] + suffix
	}
	return base
}

// Card is the card input of a resolved profile for the session called name.
func Card(id, name, mode string, p profile.Profile, mcp []string, launchCommand string) card.Input {
	b := p.Build
	version := ""
	if b.Version != nil {
		version = jsconv.String(b.Version)
	}
	return card.Input{
		ID:            id,
		Name:          name,
		Role:          b.Role,
		Type:          b.Type,
		Mode:          mode,
		Build:         b.ID,
		BuildVersion:  version,
		Layer:         string(b.LayerWord()),
		Model:         p.Model,
		Effort:        p.Effort,
		MCP:           mcp,
		SkillsFirst:   b.SkillsAsLoaded(),
		Subagents:     b.Subagents,
		RouteScope:    p.RouteScope,
		LaunchCommand: launchCommand,
		HasBudget:     b.Budget.Set,
		BudgetTokens:  b.Budget.Tokens,
		BudgetUSD:     b.Budget.USDListCap,
	}
}

// FieldsBlock is the block of brief.md that lists the launch's field values:
// the heading `## Fields`, then one `- <key>: <value>` line per field in byte
// order of the key. It is empty when the launch has no field. A value cannot
// hold a line break (profile.Resolve refuses every control character), so each
// stays on its own line.
func FieldsBlock(f profile.Fields) string {
	if f.Len() == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Fields\n")
	for _, k := range f.Sorted() {
		b.WriteString("- " + k + ": " + f.Get(k) + "\n")
	}
	return b.String()
}

// BriefFile is the brief.md the session reads: the card, a blank line, the
// skills to load first (when the build lists any), the brief as written, the
// fields block (when the launch has fields) and the JITSO rules, each after
// one blank line. The brief bytes are never trimmed: a
// brief without a final newline gets one, and the file ends with exactly one
// newline.
func BriefFile(cardText string, skillsFirst []string, briefText, fieldsBlock, rulesText string) string {
	skills := ""
	if len(skillsFirst) > 0 {
		skills = "Load first: " + strings.Join(skillsFirst, ", ") + "\n\n"
	}
	sep := ""
	if !strings.HasSuffix(briefText, "\n") {
		sep = "\n"
	}
	if fieldsBlock != "" {
		fieldsBlock += "\n"
	}
	return cardText + "\n\n" + skills + briefText + sep + "\n" + fieldsBlock + rulesText + "\n"
}

// FirstPrompt is the first prompt of a direct launch: the pointer to the
// brief, then the route scope line on a line of its own so the router reads
// it (defect S1). A fleet launch has none: the card at the top of brief.md
// carries the scope.
func FirstPrompt(briefPath string, routeScope []string) string {
	return "Read " + briefPath + " and follow it exactly. If you cannot read it, stop and say so in one line.\n" + card.ScopeLine(routeScope)
}

// MCPAfterExclude is the build's MCP list without the excluded names (exact
// matches; an unknown name changes nothing, and Run warns about it).
func MCPAfterExclude(mcp, exclude []string) []string {
	out := []string{}
	for _, name := range mcp {
		excluded := false
		for _, x := range exclude {
			if x == name {
				excluded = true
				break
			}
		}
		if !excluded {
			out = append(out, name)
		}
	}
	return out
}

// Unknown is an --mcp-exclude value that is not an MCP server of the build.
type Unknown struct {
	Name string
	// Hint is the server of the build that differs from Name only by case,
	// "" for none.
	Hint string
}

// UnknownExcludes are the distinct --mcp-exclude values that are not exactly
// one of the build's MCP servers, in the order first given (defect
// N-26). The match is against the build's list, not .mcp.json.
func UnknownExcludes(mcp, exclude []string) []Unknown {
	var out []Unknown
	seen := map[string]bool{}
	for _, name := range exclude {
		if seen[name] {
			continue
		}
		seen[name] = true
		if slices.Contains(mcp, name) {
			continue
		}
		u := Unknown{Name: name}
		for _, server := range mcp {
			if strings.EqualFold(server, name) {
				u.Hint = server
				break
			}
		}
		out = append(out, u)
	}
	return out
}

// SHA256 is the hex sha256 of text.
func SHA256(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Lineage is where a launch sits in its tree.
type Lineage struct {
	// Parent is the parent launch id, nil for a root launch.
	Parent *string
	// Root is the id of the tree's root launch, "" for a root launch.
	Root  string
	Depth int
}

// EventInput is everything the launch event records.
type EventInput struct {
	ID string
	// Name is the session name (SessionName).
	Name    string
	Args    Args
	Profile profile.Profile
	MCP     []string
	Lineage Lineage
	Repo    string
	// RepoPath and Home are set on a launch into another repository only.
	RepoPath  string
	Home      string
	Harness   string
	Argv      []string
	Prompted  bool
	BriefPath string
	BriefText string
	SessionID string
	// Cwd is the folder Orca reported for the terminal, "" for none.
	Cwd        string
	Transcript string
	Trust      trust.Outcome
	Terminal   string
	Title      string
	Now        time.Time
	// Package is the package key, nil when nothing travelled.
	Package *registry.Package
	// Settings is the settings key, nil for a harness that takes none.
	Settings *registry.Settings
	// Cloud is the cloud key of a cloud launch, nil for any other.
	Cloud *registry.Cloud
	// CloudEnvironment is the cloud environment id of a cloud launch, "" for
	// none.
	CloudEnvironment string
}

// Event is the launch event of in. flags is the argv without the program and,
// in direct mode, without the first prompt.
func Event(in EventInput) *registry.LaunchEvent {
	b := in.Profile.Build
	flags := in.Argv[1:]
	if in.Prompted {
		flags = in.Argv[1 : len(in.Argv)-1]
	}
	root := in.Lineage.Root
	if root == "" {
		root = in.ID
	}
	worktree := "primary"
	if in.Args.Worktree != nil {
		worktree = *in.Args.Worktree
	}
	permission := "bypass"
	if in.Cloud != nil {
		permission = "auto"
	}
	e := &registry.LaunchEvent{
		ID:             in.ID,
		Parent:         in.Lineage.Parent,
		Root:           root,
		Depth:          in.Lineage.Depth,
		TS:             jsonx.Time(in.Now),
		Repo:           in.Repo,
		RepoPath:       in.RepoPath,
		Home:           in.Home,
		Worktree:       worktree,
		Cwd:            nonEmpty(in.Cwd),
		Mode:           in.Args.Mode,
		Role:           b.Role,
		Type:           b.Type,
		Build:          b.ID,
		BuildVersion:   b.Version,
		Name:           in.Name,
		BuildLayer:     string(b.LayerWord()),
		BuildFile:      b.Path,
		BuildSHA256:    b.SHA256,
		Harness:        in.Harness,
		Model:          in.Profile.Model,
		Effort:         in.Profile.Effort,
		Permission:     permission,
		Flags:          append([]string{}, flags...),
		MCP:            in.MCP,
		MCPExcluded:    append([]string{}, in.Args.MCPExclude...),
		SkillsFirst:    b.SkillsFirst,
		RouteScope:     in.Profile.RouteScope,
		AgentsMD:       b.AgentsMD,
		BriefPath:      in.BriefPath,
		BriefSHA256:    SHA256(in.BriefText),
		BriefLanguage:  in.Args.BriefLanguage,
		SessionID:      in.SessionID,
		TranscriptPath: nonEmpty(in.Transcript),
		TrustDialog:    string(in.Trust),
		Orca:           registry.OrcaRef{Run: in.Args.Run, Task: in.Args.Task, Title: in.Title},
		Cloud:          in.Cloud,

		CloudEnvironment: in.CloudEnvironment,
	}
	if in.Terminal != "" {
		e.Orca.Terminal = &in.Terminal
	}
	if b.Budget.Set {
		e.Budget = &registry.Budget{Tokens: b.Budget.Tokens, USDListCap: b.Budget.USDListCap}
	}
	e.Package = in.Package
	e.Settings = in.Settings
	if f := in.Profile.Fields; f.Len() > 0 {
		e.Fields = make(map[string]string, f.Len())
		for _, k := range f.Keys() {
			e.Fields[k] = f.Get(k)
		}
	}
	return e
}

// SettingsLine is the line a launch prints after its card to name the keys of
// the owner's user settings that travel and the ones that do not: names only,
// never a value. It is "" when the owner has no key to name.
func SettingsLine(s harness.OwnerSettings) string {
	if len(s.Copied) == 0 && len(s.Cut) == 0 {
		return ""
	}
	return "settings copied: " + namesOrNone(s.Copied) + " | cut: " + namesOrNone(s.Cut)
}

func namesOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ",")
}

// UserLayerNote is the line a launch that reads the user settings layer
// prints after its settings line.
const UserLayerNote = "jitso: note: this session reads your user settings layer; claude.ai skills and MCP servers of built-in plugins cannot be cut"

// UserLayerLine is the settings line of a launch that loads claude.ai
// connectors: the connectors and the names of the keys its settings file
// overrides, never a value.
func UserLayerLine(cloud, overrides []string) string {
	return "settings: user layer (cloud connectors: " + namesOrNone(cloud) + "); overrides: " + namesOrNone(overrides)
}

// settingsRef is the settings key of the launch event, nil for a harness that
// takes no owner settings.
func settingsRef(s *harness.OwnerSettings, layer *harness.UserLayer) *registry.Settings {
	if layer != nil {
		return &registry.Settings{Mode: registry.ModeUserLayer, Overrides: append([]string{}, layer.Overrides...), Cloud: append([]string{}, layer.Cloud...)}
	}
	if s == nil {
		return nil
	}
	return &registry.Settings{Copied: append([]string{}, s.Copied...), Cut: append([]string{}, s.Cut...)}
}

// ownerSettings is what the harness gets in its SpecInput.
func ownerSettings(s *harness.OwnerSettings) harness.OwnerSettings {
	if s == nil {
		return harness.OwnerSettings{}
	}
	return *s
}

// AllowedBriefDirs are the folders a brief may be read from: the project's
// .jitso/briefs.
func AllowedBriefDirs(stateDir string) []string {
	return []string{filepath.Join(stateDir, "briefs")}
}

// subagentsOf are the harness entries of the build's subagent-tier builds.
func subagentsOf(builds []*catalog.Build) []harness.Subagent {
	out := make([]harness.Subagent, len(builds))
	for i, s := range builds {
		out[i] = harness.Subagent{Name: s.ID, Description: s.Description, Prompt: s.Prompt, Model: s.Model, Tools: s.Tools, ToolsSet: s.ToolsSet}
	}
	return out
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
