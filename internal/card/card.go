// Package card renders the launch card: six lines the launcher prints, saves
// as card.txt and puts at the top of the brief the session reads. It is pure.
//
// The fourth line is the ROUTE-SCOPE line (defect S1): it starts a line of its
// own with "ROUTE-SCOPE:", the form the instruction router reads.
package card

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/upex-galaxy/jitso/internal/jsconv"
)

// Input is what the card shows. Text fields are printed as given.
type Input struct {
	ID string
	// Name is the session name, by which a peer addresses the session; ""
	// leaves it out.
	Name string
	// Role and Type are "" for a build that names none.
	Role string
	Type string
	// Mode is direct or fleet.
	Mode  string
	Build string
	// BuildVersion is "" for a build with no version.
	BuildVersion string
	// Target and Home are the repository the worker goes into and the one
	// that launched it, both "" unless they differ.
	Target string
	Home   string
	// Layer is where the build file lives: repo or draft. The header names it
	// for a draft; "" and repo print nothing.
	Layer       string
	Model       string
	Effort      string
	MCP         []string
	SkillsFirst []string
	Subagents   []string
	RouteScope  []string
	// Permission is the permission mode the card names: bypass when empty,
	// auto for a cloud session.
	Permission string
	// LaunchCommand starts another session in the project (LaunchCommand).
	LaunchCommand string
	// HasBudget is true when the build declares a budget. BudgetTokens and
	// BudgetUSD are that budget and are read only when HasBudget is true.
	HasBudget    bool
	BudgetTokens float64
	BudgetUSD    float64
}

// Render is the card text, six lines without a trailing newline, plus the
// target line after the header of a launch into another repository:
//
//	JITSO <id> | <role>/<type> | mode <mode> (<who it asks>) | build <build> v<version>[ (<layer>)] | name <name>
//	[target <target> | home <home>]
//	model <model> effort <effort> | bypass | MCP <list> | skill <list>
//	subagents <names or unrestricted>
//	ROUTE-SCOPE: <ids>
//	launch: <command>
//	budget <n>k tokens (100%), list cap US$ <x.xx> | reports to: <whom> | log .jitso/launches.jsonl
//
// A build without a budget prints the sixth line without its first segment:
// reports to: <whom> | log .jitso/launches.jsonl. The header leaves out what
// the build does not say: <role>/<type> is the one that is set when the other
// is not, and goes with its separator when neither is; v<version> goes when
// there is no version.
func Render(in Input) string {
	asks, reports := "asks your conductor", "your conductor"
	if in.Mode == "direct" {
		asks, reports = "asks you", "you"
	}
	layer := ""
	if in.Layer != "" && in.Layer != "repo" {
		layer = " (" + in.Layer + ")"
	}
	last := "reports to: " + reports + " | log .jitso/launches.jsonl"
	if in.HasBudget {
		last = "budget " + jsconv.Number(jsRound(in.BudgetTokens/1000)) + "k tokens (100%), list cap US$ " + toFixed2(in.BudgetUSD) + " | " + last
	}
	permission := in.Permission
	if permission == "" {
		permission = "bypass"
	}
	header := "JITSO " + in.ID
	if kind := RoleType(in.Role, in.Type); kind != "" {
		header += " | " + kind
	}
	header += " | mode " + in.Mode + " (" + asks + ") | build " + in.Build
	if in.BuildVersion != "" {
		header += " v" + in.BuildVersion
	}
	header += layer
	if in.Name != "" {
		header += " | name " + in.Name
	}
	if in.Target != "" {
		header += "\ntarget " + in.Target + " | home " + in.Home
	}
	return strings.Join([]string{
		header,
		"model " + in.Model + " effort " + in.Effort + " | " + permission + " | MCP " + list(in.MCP) + " | skill " + list(in.SkillsFirst),
		"subagents " + subagents(in.Subagents),
		ScopeLine(in.RouteScope),
		"launch: " + in.LaunchCommand,
		last,
	}, "\n")
}

// RoleType is the role and the type of a session as the card and the fleet
// table show them: "<role>/<type>", the one that is set when the other is
// empty, "" when both are.
func RoleType(role, kind string) string {
	if role == "" || kind == "" {
		return role + kind
	}
	return role + "/" + kind
}

// ScopeLine is the route scope line the router reads:
// "ROUTE-SCOPE: <ids joined by ,>", or "ROUTE-SCOPE: none" for no ids. The
// card and the first prompt of a direct launch use it.
func ScopeLine(ids []string) string {
	return "ROUTE-SCOPE: " + list(ids)
}

// The launch commands the card can name.
const (
	CommandBunRun = "bun run jitso launch"
	CommandPlain  = "jitso launch"
)

// LaunchCommand is the command that starts another session in the project,
// from the content of its package.json: `bun run jitso launch` when the file
// declares a jitso script (DeclaresJitsoScript), else `jitso launch`. A
// missing or unusable file is the plain command.
func LaunchCommand(packageJSON []byte) string {
	if DeclaresJitsoScript(packageJSON) {
		return CommandBunRun
	}
	return CommandPlain
}

// DeclaresJitsoScript is true when the package.json declares a `jitso` script:
// a JSON string with a value that is not blank (defect N-26).
// The card and the guard hook share it. A missing or unusable file declares
// nothing.
func DeclaresJitsoScript(packageJSON []byte) bool {
	var pkg struct {
		Scripts map[string]any `json:"scripts"`
	}
	if json.Unmarshal(packageJSON, &pkg) != nil {
		return false
	}
	script, ok := pkg.Scripts["jitso"].(string)
	return ok && strings.TrimSpace(script) != ""
}

func list(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ",")
}

// subagents is "unrestricted (harness default)" for none; a listed set is a
// suggestion, never a limit.
func subagents(names []string) string {
	if len(names) == 0 {
		return "unrestricted (harness default)"
	}
	return strings.Join(names, ",") + " (suggested; others allowed)"
}

// jsRound is JavaScript Math.round: the nearest integer, halves toward +Inf.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	return r
}

// toFixed2 is JavaScript Number.prototype.toFixed(2). It differs from
// strconv's 'f' rounding only on an exact tie (0.125 is "0.13" in
// JavaScript, which takes the larger candidate, and "0.12" in Go).
func toFixed2(x float64) string {
	if math.IsNaN(x) {
		return "NaN"
	}
	if math.IsInf(x, 0) {
		return jsconv.Number(x)
	}
	if abs := math.Abs(x); abs*8 == math.Trunc(abs*8) && abs*4 != math.Trunc(abs*4) {
		// An exact tie at the third decimal: round the magnitude up.
		s := strconv.FormatFloat(abs+0.001, 'f', 2, 64)
		if x < 0 {
			return "-" + s
		}
		return s
	}
	return strconv.FormatFloat(x, 'f', 2, 64)
}
