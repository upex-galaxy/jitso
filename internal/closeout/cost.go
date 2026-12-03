package closeout

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/upex-galaxy/jitso/internal/fail"
	"github.com/upex-galaxy/jitso/internal/registry"
	"github.com/upex-galaxy/jitso/internal/usage"
)

// CostUsage is the reason of every rejection of the arguments of jitso cost.
const CostUsage = "usage: jitso cost <transcript|session-id|launch-id>"

// CostDeps is what Cost needs from the outside.
type CostDeps struct {
	// Home is the owner's home folder; a Claude session id is looked up in
	// <Home>/.claude/projects/*/<id>.jsonl.
	Home string
	// Launches reads the registry; it is called only for a launch id.
	Launches func() ([]registry.Launch, error)
	// LoadPrices reads the owner's prices (catalog.LoadPrices); nil is the
	// built-in table alone.
	LoadPrices func() (usage.Prices, error)
}

// ParseCostArgs is the one argument of `jitso cost <arg>`: exactly one word
// that is not a flag, else a rejection (exit 2).
func ParseCostArgs(args []string) (string, error) {
	if len(args) != 1 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return "", fail.Rejected(CostUsage)
	}
	return args[0], nil
}

// Cost prices any Claude Code transcript with the estimator of close and
// returns the lines for stdout: the tokens line, the cost line and, when the
// transcript has a subagents folder with transcripts, one line that counts
// them. arg is a path to a .jsonl file, a launch id of the registry or a
// Claude session id. An arg that names no readable transcript is exit 3.
func Cost(arg string, d CostDeps) (string, error) {
	path, err := costTranscript(arg, d)
	if err != nil {
		return "", err
	}
	var prices usage.Prices
	if d.LoadPrices != nil {
		if prices, err = d.LoadPrices(); err != nil {
			return "", err
		}
	}
	totals, err := SumTranscript(path)
	if err != nil {
		return "", fail.Envf("could not read the transcript %s: %s", path, err)
	}
	out := TokensLine(&totals) + "\n" + CostLine(prices.Cost(totals)) + "\n"
	if totals.SubagentFiles > 0 {
		out += "subagents: " + strconv.Itoa(totals.SubagentFiles) + " transcript(s) included\n"
	}
	return strings.TrimSuffix(out, "\n"), nil
}

// costTranscript is the transcript file arg names.
func costTranscript(arg string, d CostDeps) (string, error) {
	switch {
	case registry.IsLaunchID(arg):
		return launchTranscript(arg, d)
	case strings.ContainsAny(arg, "/\\") || strings.HasSuffix(arg, ".jsonl"):
		if !isFile(arg) {
			return "", fail.RejectedEnvf("transcript file not found: %s", arg)
		}
		return arg, nil
	}
	root := filepath.Join(d.Home, ".claude", "projects")
	dirs, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	for _, dir := range dirs {
		if path := filepath.Join(root, dir.Name(), arg+".jsonl"); isFile(path) {
			return path, nil
		}
	}
	return "", fail.RejectedEnvf("no transcript for %q (not a session id under %s, not a launch id)", arg, root)
}

// launchTranscript is the transcript_path of a launch of the registry.
func launchTranscript(id string, d CostDeps) (string, error) {
	launches, err := d.Launches()
	if err != nil {
		return "", err
	}
	l, ok := registry.Find(launches, id)
	if !ok {
		return "", fail.RejectedEnvf("unknown launch %s", id)
	}
	if h, ok := l.Launch.String("harness"); ok && h != "" && h != "claude" {
		return "", fail.RejectedEnvf("launch %s ran in %s: only Claude Code transcripts are read", id, h)
	}
	path, _ := l.Launch.String("transcript_path")
	if path == "" || !isFile(path) {
		return "", fail.RejectedEnvf("launch %s has no readable transcript", id)
	}
	return path, nil
}
