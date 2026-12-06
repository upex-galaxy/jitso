// Package dispatchprefs manages global and per-project agent dispatch
// preferences: preferred harness, model and optional effort per task tier,
// with strict schema/harness validation, soft model warnings, and sync to a
// compact markdown summary (~120 tokens) imported by global instruction files.
package dispatchprefs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// Relative paths of the preference files and generated summary.
const (
	GlobalRelPath  = ".jitso/dispatch-preferences.yaml"
	ProjectRelPath = "jitso/dispatch-preferences.yaml"
	SummaryRelPath = ".agents/DISPATCH-PREFERENCES.md"
	ImportLine     = "@DISPATCH-PREFERENCES.md"
	SchemaVersion  = 1
)

// Tiers is the canonical order of task tiers.
var Tiers = []string{"conductor", "operator", "worker", "subagent", "reviewer"}

// Harnesses is the list of harnesses JITSO recognizes for dispatch preferences.
var Harnesses = []string{"claude", "codex", "antigravity", "opencode", "pi"}

// Efforts is the list of optional effort levels.
var Efforts = []string{"low", "medium", "high", "max"}

// Entry is the preferred harness, model and optional effort for one tier.
type Entry struct {
	Harness string `yaml:"harness" json:"harness"`
	Model   string `yaml:"model" json:"model"`
	Effort  string `yaml:"effort,omitempty" json:"effort,omitempty"`
}

// File is one dispatch-preferences.yaml document.
type File struct {
	Version int              `yaml:"version"`
	Tiers   map[string]Entry `yaml:"tiers"`
}

// ResolvedEntry is one tier after merging project preferences over global ones.
type ResolvedEntry struct {
	Tier    string `json:"tier"`
	Harness string `json:"harness"`
	Model   string `json:"model"`
	Effort  string `json:"effort,omitempty"`
	Source  string `json:"source"`
}

// GlobalPath returns ~/.jitso/dispatch-preferences.yaml under home.
func GlobalPath(home string) string {
	return filepath.Join(home, filepath.FromSlash(GlobalRelPath))
}

// ProjectPath returns <primary>/jitso/dispatch-preferences.yaml.
func ProjectPath(primary string) string {
	return filepath.Join(primary, filepath.FromSlash(ProjectRelPath))
}

// SummaryPath returns ~/.agents/DISPATCH-PREFERENCES.md under home.
func SummaryPath(home string) string {
	return filepath.Join(home, filepath.FromSlash(SummaryRelPath))
}

// Default returns a starter preference file with sensible defaults for all tiers.
func Default() File {
	return File{
		Version: SchemaVersion,
		Tiers: map[string]Entry{
			"conductor": {Harness: "claude", Model: "claude-opus-4-6", Effort: "high"},
			"operator":  {Harness: "claude", Model: "claude-sonnet-4-6", Effort: "medium"},
			"worker":    {Harness: "codex", Model: "gpt-5.4", Effort: "medium"},
			"subagent":  {Harness: "claude", Model: "claude-haiku-4-5", Effort: "low"},
			"reviewer":  {Harness: "claude", Model: "claude-sonnet-4-6", Effort: "high"},
		},
	}
}

// ValidateTier checks that tier is one of Tiers.
func ValidateTier(tier string) error {
	if !slices.Contains(Tiers, tier) {
		return fmt.Errorf("unknown tier %q (expected one of: %s)", tier, strings.Join(Tiers, ", "))
	}
	return nil
}

// ValidateHarness checks that harness is one of Harnesses.
func ValidateHarness(harness string) error {
	if !slices.Contains(Harnesses, harness) {
		return fmt.Errorf("unknown harness %q (expected one of: %s)", harness, strings.Join(Harnesses, ", "))
	}
	return nil
}

// ValidateEffort checks that an optional effort value is empty or one of Efforts.
func ValidateEffort(effort string) error {
	if effort == "" {
		return nil
	}
	if !slices.Contains(Efforts, effort) {
		return fmt.Errorf("unknown effort %q (expected one of: %s)", effort, strings.Join(Efforts, ", "))
	}
	return nil
}

var (
	claudePrefixes      = []string{"claude-opus-", "claude-sonnet-", "claude-haiku-", "claude-fable-", "claude-mythos-"}
	claudeAliases       = []string{"opus", "sonnet", "haiku"}
	codexPrefixes       = []string{"gpt-4", "gpt-5", "o1", "o3", "o4", "codex-"}
	antigravityPrefixes = []string{"gemini-", "claude-", "gpt-"}
)

// ValidateModel checks that harness is known and model is syntactically valid
// (non-empty, without spaces or control characters). If the model is not in
// JITSO's built-in heuristic or extraModels, ValidateModel accepts it (nil err)
// and returns a non-empty warning describing how to list real models for that
// harness.
func ValidateModel(harness, model string, extraModels []string) (string, error) {
	if err := ValidateHarness(harness); err != nil {
		return "", err
	}
	if !isSafeToken(model) {
		return "", fmt.Errorf("model %q must be a non-empty identifier without spaces or control characters", model)
	}
	if slices.Contains(extraModels, model) {
		return "", nil
	}
	switch harness {
	case "claude":
		if slices.Contains(claudeAliases, model) || hasAnyPrefix(model, claudePrefixes) {
			return "", nil
		}
	case "codex":
		if hasAnyPrefix(model, codexPrefixes) {
			return "", nil
		}
	case "antigravity":
		if hasAnyPrefix(model, antigravityPrefixes) {
			return "", nil
		}
	case "opencode", "pi":
		if isProviderModel(model) || hasAnyPrefix(model, claudePrefixes) || hasAnyPrefix(model, codexPrefixes) || hasAnyPrefix(model, antigravityPrefixes) {
			return "", nil
		}
	default:
		return "", fmt.Errorf("unknown harness %q", harness)
	}
	return fmt.Sprintf("model %q is not recognized for harness %q (accepted anyway; %s)", model, harness, modelListHint(harness)), nil
}

func modelListHint(harness string) string {
	switch harness {
	case "antigravity":
		return `run "agy models" to list available models`
	case "codex":
		return `run "codex debug models" to list available models`
	case "opencode":
		return `run "opencode models" to list available models`
	case "pi":
		return `check available models in "pi"`
	case "claude":
		return "Claude accepts aliases and full model IDs"
	default:
		return "verify the model id with your harness"
	}
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) && len(s) > len(p) {
			return true
		}
		// Allow exact match for short OpenAI families like "o3" or "o4-mini".
		if s == p && !strings.HasSuffix(p, "-") {
			return true
		}
	}
	return false
}

func isProviderModel(s string) bool {
	provider, model, ok := strings.Cut(s, "/")
	return ok && isSafeToken(provider) && isSafeToken(model) && !strings.Contains(provider, "/")
}

func isSafeToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// ValidateEntry validates one tier's entry: tier, harness, effort and model
// syntax are validated strictly, while unrecognized models return a soft
// warning and a nil error.
func ValidateEntry(tier string, e Entry, extraModels []string) (string, error) {
	if err := ValidateTier(tier); err != nil {
		return "", err
	}
	if e.Harness == "" {
		return "", fmt.Errorf("tiers.%s.harness is required", tier)
	}
	if err := ValidateHarness(e.Harness); err != nil {
		return "", fmt.Errorf("tiers.%s: %w", tier, err)
	}
	if e.Model == "" {
		return "", fmt.Errorf("tiers.%s.model is required", tier)
	}
	warn, err := ValidateModel(e.Harness, e.Model, extraModels)
	if err != nil {
		return "", fmt.Errorf("tiers.%s: %w", tier, err)
	}
	if err := ValidateEffort(e.Effort); err != nil {
		return "", fmt.Errorf("tiers.%s: %w", tier, err)
	}
	if warn != "" {
		return fmt.Sprintf("tiers.%s: %s", tier, warn), nil
	}
	return "", nil
}

// Parse decodes and validates a dispatch-preferences.yaml document.
// Schema, tiers, harnesses, efforts and model syntax are checked strictly;
// unrecognized models are accepted and returned as soft warnings.
func Parse(data []byte, extraModels []string) (File, []string, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return File{}, nil, errors.New("dispatch-preferences.yaml is empty")
	}
	var root yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&root); err != nil {
		return File{}, nil, fmt.Errorf("invalid YAML: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return File{}, nil, errors.New("dispatch-preferences.yaml must contain a single YAML document")
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return File{}, nil, errors.New("dispatch-preferences.yaml must be a YAML mapping")
	}
	doc := root.Content[0]
	seenTop := map[string]bool{}
	for i := 0; i+1 < len(doc.Content); i += 2 {
		k := doc.Content[i].Value
		if seenTop[k] {
			return File{}, nil, fmt.Errorf("duplicate top-level key %q", k)
		}
		seenTop[k] = true
		if k != "version" && k != "tiers" {
			return File{}, nil, fmt.Errorf("unknown top-level key %q (allowed: version, tiers)", k)
		}
		if k == "tiers" && doc.Content[i+1].Kind == yaml.MappingNode {
			seenTier := map[string]bool{}
			tNode := doc.Content[i+1]
			for j := 0; j+1 < len(tNode.Content); j += 2 {
				tk := tNode.Content[j].Value
				if seenTier[tk] {
					return File{}, nil, fmt.Errorf("duplicate tier %q", tk)
				}
				seenTier[tk] = true
			}
		}
	}

	var f File
	decStrict := yaml.NewDecoder(bytes.NewReader(data))
	decStrict.KnownFields(true)
	if err := decStrict.Decode(&f); err != nil {
		return File{}, nil, fmt.Errorf("invalid schema: %w", err)
	}
	if f.Version != 0 && f.Version != SchemaVersion {
		return File{}, nil, fmt.Errorf("unsupported version %d (expected %d)", f.Version, SchemaVersion)
	}
	if f.Version == 0 {
		f.Version = SchemaVersion
	}
	if len(f.Tiers) == 0 {
		return File{}, nil, errors.New("tiers must define at least one tier")
	}

	tiers := make([]string, 0, len(f.Tiers))
	for tier := range f.Tiers {
		tiers = append(tiers, tier)
	}
	slices.Sort(tiers)

	var warnings []string
	for _, tier := range tiers {
		warn, err := ValidateEntry(tier, f.Tiers[tier], extraModels)
		if err != nil {
			return File{}, nil, err
		}
		if warn != "" {
			warnings = append(warnings, warn)
		}
	}
	return f, warnings, nil
}

// Marshal encodes f as deterministic YAML with tiers in canonical order.
func Marshal(f File) ([]byte, error) {
	v := f.Version
	if v == 0 {
		v = SchemaVersion
	}
	var b strings.Builder
	fmt.Fprintf(&b, "version: %d\ntiers:\n", v)
	for _, tier := range Tiers {
		e, ok := f.Tiers[tier]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "  %s:\n", tier)
		fmt.Fprintf(&b, "    harness: %s\n", yamlScalar(e.Harness))
		fmt.Fprintf(&b, "    model: %s\n", yamlScalar(e.Model))
		if e.Effort != "" {
			fmt.Fprintf(&b, "    effort: %s\n", yamlScalar(e.Effort))
		}
	}
	return []byte(b.String()), nil
}

func yamlScalar(s string) string {
	// Quote only if the scalar could be misread by YAML.
	if strings.ContainsAny(s, ":#{}[],&*?|-<>=!%@`\"' ") {
		out, err := yaml.Marshal(s)
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return s
}

// Merge combines optional global and project preference files with precedence
// project > global. Returned entries are in canonical tier order.
func Merge(global, project *File) []ResolvedEntry {
	var out []ResolvedEntry
	for _, tier := range Tiers {
		if project != nil {
			if e, ok := project.Tiers[tier]; ok {
				out = append(out, ResolvedEntry{
					Tier:    tier,
					Harness: e.Harness,
					Model:   e.Model,
					Effort:  e.Effort,
					Source:  "project",
				})
				continue
			}
		}
		if global != nil {
			if e, ok := global.Tiers[tier]; ok {
				out = append(out, ResolvedEntry{
					Tier:    tier,
					Harness: e.Harness,
					Model:   e.Model,
					Effort:  e.Effort,
					Source:  "global",
				})
			}
		}
	}
	return out
}
