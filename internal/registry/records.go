package registry

import (
	"encoding/json"

	"github.com/upex-galaxy/jitso/internal/usage"
)

// Record is an event a writer appends: one of *LaunchEvent, *EndEvent or
// *LinkEvent. Append sets V and Event itself.
type Record interface {
	kind() string
	stamp()
}

// Field rules shared by the records, matching what a launch writes:
// a field written as null is a pointer without omitempty (nil is
// null); a list is never null (stamp turns a nil slice into []); only fields
// left out when unset carry omitempty.

// LaunchEvent is the event a launch writes once its terminal is up.
type LaunchEvent struct {
	V      int     `json:"v"`
	Event  string  `json:"event"`
	ID     string  `json:"id"`
	Parent *string `json:"parent"`
	Root   string  `json:"root"`
	Depth  int     `json:"depth"`
	TS     string  `json:"ts"`
	Repo   string  `json:"repo"`
	// RepoPath and Home are set on a launch into another repository only: the
	// target's primary checkout, which Repo names, and the primary checkout
	// that launched it, whose registry this line is in.
	RepoPath string  `json:"repo_path,omitempty"`
	Home     string  `json:"home,omitempty"`
	Worktree string  `json:"worktree"`
	Cwd      *string `json:"cwd"`
	Mode     string  `json:"mode"`
	Role     string  `json:"role"`
	Type     string  `json:"type"`
	// Build is the id of the build the session was launched from and
	// BuildVersion its version, as the build file spells it.
	Build        string `json:"build"`
	BuildVersion any    `json:"build_version"`
	// Name is the session name, by which a peer addresses the session. A line
	// of an older binary has none.
	Name string `json:"name,omitempty"`
	// BuildLayer, BuildFile and BuildSHA256 name the file the session was
	// launched from: its layer (repo or draft), its real absolute path
	// and the SHA-256 of its bytes.
	BuildLayer     string   `json:"build_layer"`
	BuildFile      string   `json:"build_file"`
	BuildSHA256    string   `json:"build_sha256"`
	Harness        string   `json:"harness"`
	Model          string   `json:"model"`
	Effort         string   `json:"effort"`
	Permission     string   `json:"permission"`
	Flags          []string `json:"flags"`
	MCP            []string `json:"mcp"`
	MCPExcluded    []string `json:"mcp_excluded"`
	SkillsFirst    []string `json:"skills_first"`
	RouteScope     []string `json:"route_scope"`
	AgentsMD       string   `json:"agents_md"`
	BriefPath      string   `json:"brief_path"`
	BriefSHA256    string   `json:"brief_sha256"`
	BriefLanguage  string   `json:"brief_language"`
	SessionID      string   `json:"session_id"`
	TranscriptPath *string  `json:"transcript_path"`
	TrustDialog    string   `json:"trust_dialog"`
	Orca           OrcaRef  `json:"orca"`
	Budget         *Budget  `json:"budget,omitempty"`
	// Fields are the --field values of the launch, key to value, in key
	// order; the key is left out when the launch has none.
	Fields map[string]string `json:"fields,omitempty"`
	// Package is what travelled with the launch beyond its own files; the key
	// is left out when nothing did.
	Package *Package `json:"package,omitempty"`
	// Settings names the keys of the owner's user settings a claude launch
	// copied and cut; the key is left out for a harness that takes none.
	Settings *Settings `json:"settings,omitempty"`
	// Cloud is set on a launch that runs as a Claude Code cloud session
	// (jitso launch --cloud); the key is left out otherwise.
	Cloud *Cloud `json:"cloud,omitempty"`
	// CloudEnvironment is the Claude Code cloud environment id a cloud launch
	// asked for (--cloud-env or the owner's default); the key is left out when
	// none was chosen.
	CloudEnvironment string `json:"cloud_environment,omitempty"`
}

// Cloud is the cloud key of a launch event. SessionID and URL are null when
// the url did not show on the screen in time; Commit is the pushed commit the
// session starts from (null when the remote has no such branch); Unpushed is
// true when --allow-unpushed let the launch go with a branch that was not
// pushed.
type Cloud struct {
	SessionID *string `json:"session_id"`
	URL       *string `json:"url"`
	Branch    string  `json:"branch"`
	Commit    *string `json:"commit"`
	Unpushed  bool    `json:"unpushed"`
}

// Settings is the settings key of a launch event: top-level key names only,
// sorted, never a value. A copy launch writes {"copied", "cut"}; a launch that
// reads the user settings layer (claude.ai connectors) writes {"mode":
// "user-layer", "overrides", "cloud"}, set by Mode.
type Settings struct {
	Copied []string
	Cut    []string
	// Mode is ModeUserLayer, or "" for a copy launch.
	Mode string
	// Overrides are the keys of the settings file of a user-layer launch, and
	// Cloud the connector names it loads.
	Overrides []string
	Cloud     []string
}

// ModeUserLayer is the mode of a launch whose session reads the user settings
// layer.
const ModeUserLayer = "user-layer"

// MarshalJSON writes the shape of the launch's mode.
func (s Settings) MarshalJSON() ([]byte, error) {
	if s.Mode == ModeUserLayer {
		return json.Marshal(struct {
			Mode      string   `json:"mode"`
			Overrides []string `json:"overrides"`
			Cloud     []string `json:"cloud"`
		}{s.Mode, nonNil(s.Overrides), nonNil(s.Cloud)})
	}
	return json.Marshal(struct {
		Copied []string `json:"copied"`
		Cut    []string `json:"cut"`
	}{nonNil(s.Copied), nonNil(s.Cut)})
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// Package is the package key of a launch event.
type Package struct {
	// Skills are the skills copied into the launch, in skills_first order.
	Skills []PackageSkill `json:"skills"`
	// Guard is true when the guard hook travelled in the session's settings.
	Guard bool `json:"guard"`
	// JitsoSkill is true when the embedded jitso skill travelled.
	JitsoSkill bool `json:"jitso_skill"`
	// Flag is how the package folder reached the harness: add-dir, or none
	// when no folder was written.
	Flag string `json:"flag"`
}

// PackageSkill is one copied skill: its name, its scope and the SHA-256 of
// its tree.
type PackageSkill struct {
	Name   string `json:"name"`
	Scope  string `json:"scope"`
	SHA256 string `json:"sha256"`
}

// OrcaRef is the orca field of a launch event.
type OrcaRef struct {
	Run  *string `json:"run"`
	Task *string `json:"task"`
	// Terminal is the Orca handle, null for a cloud launch (its terminal only
	// gave the creation a TTY and is closed).
	Terminal *string `json:"terminal"`
	Title    string  `json:"title"`
}

// Budget is the budget of the build a launch ran.
type Budget struct {
	Tokens     float64 `json:"tokens"`
	USDListCap float64 `json:"usd_list_cap"`
}

func (*LaunchEvent) kind() string { return KindLaunch }

func (e *LaunchEvent) stamp() {
	e.V, e.Event = Version, KindLaunch
	for _, list := range []*[]string{&e.Flags, &e.MCP, &e.MCPExcluded, &e.SkillsFirst, &e.RouteScope} {
		if *list == nil {
			*list = []string{}
		}
	}
}

// EndEvent marks a launch as ended (jitso close, reap, the SessionEnd hook).
type EndEvent struct {
	V               int     `json:"v"`
	Event           string  `json:"event"`
	ID              string  `json:"id"`
	TS              string  `json:"ts"`
	Source          string  `json:"source"`
	OutcomeReported string  `json:"outcome_reported"`
	FooterPath      *string `json:"footer_path"`
	DurationS       int64   `json:"duration_s"`
	// Tokens is set only by jitso close: the key is left out of every other
	// end event, and a close with no readable transcript writes it as null.
	Tokens *Tokens `json:"tokens,omitempty"`
	// ReportPath is the report.md a session left in its launch folder; the
	// key is left out when there is none (jitso close only).
	ReportPath string `json:"report_path,omitempty"`
}

// Tokens is the tokens field of a close end event; a nil Totals is JSON null.
type Tokens struct {
	Totals *usage.Totals
	// Cost is the estimate of the totals at API list prices, nil to leave the
	// two keys out.
	Cost *Cost
}

// Cost is the USD estimate of a close: USD is nil (JSON null) when a model
// has no price, AsOf the date of the prices used.
type Cost struct {
	USD  *float64
	AsOf string
}

// MarshalJSON writes the totals with the estimate, or null when there are no
// totals.
func (t Tokens) MarshalJSON() ([]byte, error) {
	if t.Totals == nil {
		return []byte("null"), nil
	}
	if t.Cost == nil {
		return json.Marshal(t.Totals)
	}
	return json.Marshal(struct {
		*usage.Totals
		USDEstimate *float64 `json:"usd_estimate"`
		PricesAsOf  string   `json:"prices_as_of"`
	}{t.Totals, t.Cost.USD, t.Cost.AsOf})
}

func (*EndEvent) kind() string { return KindEnd }
func (e *EndEvent) stamp()     { e.V, e.Event = Version, KindEnd }

// LinkEvent says that the session From sent something to the session To
// (jitso link). It holds who, never what: no title and no message text.
type LinkEvent struct {
	V     int     `json:"v"`
	Event string  `json:"event"`
	TS    string  `json:"ts"`
	From  LinkEnd `json:"from"`
	To    LinkEnd `json:"to"`
}

// LinkEnd names one side of a link: its launch id, its Orca terminal handle or
// both. A side that is not known is null; at least one is set.
type LinkEnd struct {
	ID     *string `json:"id"`
	Handle *string `json:"handle"`
}

func (*LinkEvent) kind() string { return KindLink }
func (e *LinkEvent) stamp()     { e.V, e.Event = Version, KindLink }
