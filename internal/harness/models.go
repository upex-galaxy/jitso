package harness

import (
	"regexp"
	"strings"
)

// Model families and the harnesses that run them. A model id names a family
// by its shape (`gpt-6.3-astra` is an OpenAI model, `claude-opus-5-5` an
// Anthropic one), and a harness runs only the families its CLI is wired to.
// This is the one table JITSO checks a build's model against its harness
// with, so a pairing that would crash the session at startup is rejected
// before anything is launched. A model id JITSO cannot place in a family (a
// custom or provider-prefixed one such as `opencode/foo` or
// `anthropic/claude-haiku-5-5`) is never refused: the harness knows it.
const (
	FamilyAnthropic = "anthropic"
	FamilyOpenAI    = "openai"
	FamilyGoogle    = "google"
)

// familyHarnesses is, per family, the harnesses that run it; the first one is
// the harness JITSO tells the owner to write. opencode and pi route to any
// provider, and agy serves Gemini, Claude and GPT models (the same reach
// dispatchprefs.ValidateModel gives it), so they take more than one family.
var familyHarnesses = map[string][]string{
	FamilyAnthropic: {"claude", "antigravity", "opencode", "pi"},
	FamilyOpenAI:    {"codex", "antigravity", "opencode", "pi"},
	FamilyGoogle:    {"antigravity", "opencode", "pi"},
}

var (
	googleModel    = regexp.MustCompile(`^(gemini-|(neon|hydrogen)([-._]|$))`)
	anthropicModel = regexp.MustCompile(`^(claude-|(opus|sonnet|haiku|fable)([-._]|$))`)
	openaiModel    = regexp.MustCompile(`^(gpt-|gpt[0-9]|codex|o[134]([-._]|$)|astra([-._]|$))`)
	// openaiToken finds a family word inside an id such as `x-6.3-astra`.
	openaiToken = regexp.MustCompile(`(^|[-._])astra([-._]|$)`)
	googleToken = regexp.MustCompile(`(^|[-._])(neon|hydrogen)([-._]|$)`)
)

// ModelFamily is the family of a model id, "" when it cannot be placed. A
// provider-prefixed id (`provider/model`) is never placed.
func ModelFamily(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" || strings.Contains(m, "/") {
		return ""
	}
	switch {
	case googleModel.MatchString(m):
		return FamilyGoogle
	case anthropicModel.MatchString(m):
		return FamilyAnthropic
	case openaiModel.MatchString(m):
		return FamilyOpenAI
	case openaiToken.MatchString(m):
		return FamilyOpenAI
	case googleToken.MatchString(m):
		return FamilyGoogle
	}
	return ""
}

// ModelProblem is why model cannot run on the harness with id harnessID, ""
// when it can (or when the model belongs to no known family). written says the
// build wrote a harness key: without one the message says the harness is the
// default and tells the owner to add the key. defaultID is that default.
func ModelProblem(model, harnessID string, written bool, defaultID string) string {
	family := ModelFamily(model)
	if family == "" {
		return ""
	}
	allowed := familyHarnesses[family]
	for _, h := range allowed {
		if h == harnessID {
			return ""
		}
	}
	want := allowed[0]
	if !written {
		return `model "` + model + `" is ` + article(family) + ` ` + family + ` model but the build has no harness, which defaults to ` + defaultID + `: add harness: ` + want
	}
	return `model "` + model + `" is ` + article(family) + ` ` + family + ` model and does not run on harness "` + harnessID + `": set harness: ` + want + ` or pick a model that ` + harnessID + ` runs`
}

func article(family string) string {
	if family == FamilyAnthropic || family == FamilyOpenAI {
		return "an"
	}
	return "a"
}
