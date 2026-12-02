package catalog

import (
	"slices"
	"strings"

	"github.com/upex-galaxy/jitso/internal/jsconv"
)

// The keys a build file may carry (docs/build-schema.md, "The build file").
// Any other key is unknown: a problem in a draft, a warning in a saved build.
var (
	knownKeys = []string{
		"id", "status", "tier", "model", "effort", "description", "prompt", "tools",
		"route_scope", "budget", "harness", "skills_first", "mcp", "requires",
		"subagents", "version", "role", "type", "work_kind", "mode_default", "agents_md",
	}
	knownBudgetKeys = []string{"tokens", "usd_list_cap"}
	// keyAliases are the likely mistakes, answered before the edit distance.
	keyAliases = map[string]string{"skills": "skills_first", "skill": "skills_first", "servers": "mcp"}
)

// hintDistance is the largest edit distance at which a known key is offered
// as the one the author meant.
const hintDistance = 2

// UnknownKey is a key of a build file that the schema does not know. Key is
// written budget.<key> for a key inside budget.
type UnknownKey struct {
	Key  string
	Hint string
}

func (u UnknownKey) hint() string {
	if u.Hint == "" {
		return ""
	}
	return ` (did you mean "` + u.Hint + `"?)`
}

// Problem is the text of the unknown key as a problem of a draft.
func (u UnknownKey) Problem() string {
	return `unknown key "` + u.Key + `"` + u.hint()
}

// Warning is the stderr line of the unknown key in the saved build shown as
// display.
func (u UnknownKey) Warning(display string) string {
	return "jitso: warning: build " + display + ` has an unknown key "` + u.Key + `"` + u.hint() + "; it is ignored"
}

// unknownKeys are the keys of p the schema does not know, in document order,
// the keys of budget after the top-level ones.
func unknownKeys(p *Map) []UnknownKey {
	var out []UnknownKey
	for _, k := range p.Keys() {
		if slices.Contains(knownKeys, k) {
			continue
		}
		hint, ok := keyAliases[k]
		if !ok {
			hint = nearestKey(k, knownKeys)
		}
		out = append(out, UnknownKey{Key: k, Hint: hint})
	}
	if budget, ok := p.Value("budget").(*Map); ok {
		for _, k := range budget.Keys() {
			if !slices.Contains(knownBudgetKeys, k) {
				out = append(out, UnknownKey{Key: "budget." + k, Hint: nearestKey(k, knownBudgetKeys)})
			}
		}
	}
	return out
}

// nearestKey is the known key closest to k within hintDistance, the first of
// the list on a tie, "" for none.
func nearestKey(k string, known []string) string {
	best, bestD := "", hintDistance+1
	for _, c := range known {
		if d := editDistance(strings.ToLower(k), c); d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

// editDistance is the Levenshtein distance of a and b.
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// shadowedSkills are the user:<name> items of skills_first whose name is a
// project skill: the session loads the project's (docs/decisions.md, Release
// 6, O3). Only an item that would otherwise be valid counts: the user's copy
// exists and the user allowlist lets it through.
func shadowedSkills(p *Map, cfg Config) []string {
	var out []string
	u := cfg.User
	for _, item := range jsconv.Strings(p.Value("skills_first")) {
		name, ok := UserName(item)
		if !ok || u.Err != nil || (!Open(u.Skills) && !slices.Contains(u.Skills, name)) || !u.hasSkill(name) {
			continue
		}
		if cfg.OwnsSkill(name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// ShadowWarning is the stderr line for a user skill that a project skill
// shadows.
func ShadowWarning(name string) string {
	return "jitso: warning: user skill \"" + name + "\" has the name of a project skill; the session loads the project's " + name + " (write \"" + name + "\" to silence this)"
}
