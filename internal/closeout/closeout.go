// Package closeout is `jitso close <launch_id>`: it reads the screen footer of
// the launch's terminal, closes that one terminal (never the worktree-wide
// close), reads the terminal list to confirm it is gone, and only then saves
// the footer and writes the end event, because a success code describes the
// call, not the outcome.
//
// The package is named closeout so it does not shadow the close builtin.
package closeout

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/upex-galaxy/jitso/internal/fail"
	"github.com/upex-galaxy/jitso/internal/jsonx"
	"github.com/upex-galaxy/jitso/internal/orca"
	"github.com/upex-galaxy/jitso/internal/registry"
	"github.com/upex-galaxy/jitso/internal/usage"
	"github.com/upex-galaxy/jitso/internal/workspacemcp"
)

// Usage is the reason of every rejection of the arguments.
const Usage = "usage: jitso close <launch_id>"

// Orca is the part of the Orca client close calls.
type Orca interface {
	ReadScreen(handle string) (string, error)
	CloseTerminal(handle string) error
	ListHandles() ([]string, error)
}

// Deps is what Run needs from the outside.
type Deps struct {
	// StateDir is the .jitso/ folder of the primary checkout; the footer goes
	// to <StateDir>/launches/<id>/footer.txt.
	StateDir string
	Store    registry.Store
	Orca     Orca
	Now      func() time.Time
	// Warn receives a warning that does not fail the close (an unreadable
	// transcript); nil drops it.
	Warn func(string)
	// LoadPrices reads the owner's prices (catalog.LoadPrices); nil is the
	// built-in table alone. An error stops a close that has something to end,
	// before the terminal is touched.
	LoadPrices func() (usage.Prices, error)
}

// appendFrom is the part of the file store that checks and writes under one
// hold of the lock.
type appendFrom interface {
	AppendFrom(func(registryText []byte) registry.Record) error
}

// ParseArgs is the launch id of `jitso close <launch_id>`: exactly one
// argument of the exact id form, else a rejection (exit 2).
func ParseArgs(args []string) (string, error) {
	if len(args) != 1 || !registry.IsLaunchID(args[0]) {
		return "", fail.Rejected(Usage)
	}
	return args[0], nil
}

// Run closes the launch and returns the line for stdout.
//
// An unknown launch, or one with no terminal handle, is a rejection (exit 2).
// Any Orca or file failure is a plain error (exit 3). A launch that already has
// an end event keeps it: no second event is written, but the terminal is still
// closed and listed. A terminal Orca reports as stale (the owner closed it) is
// treated as closed.
//
// For a launch that is still running the order is: read the footer, close the
// terminal, list the terminals, and only then write footer.txt and the end
// event (defect N-28). A failure at any step writes nothing, so
// the launch stays running: a later close retries cleanly, and reap ends it
// once the terminal is gone.
func Run(id string, d Deps) (string, error) {
	launches, err := registry.ReadLaunches(d.Store)
	if err != nil {
		return "", err
	}
	l, ok := registry.Find(launches, id)
	if !ok {
		return "", fail.Rejectedf("unknown launch %s", id)
	}
	if _, isCloud := l.Launch.Get("cloud"); isCloud {
		return closeCloud(l, launches, d)
	}
	handle, ok := l.Launch.String("orca.terminal")
	if !ok {
		return "", fail.Rejectedf("launch %s has no terminal handle", id)
	}

	var footer footerText
	var prices usage.Prices
	if !l.Ended() {
		if d.LoadPrices != nil {
			if prices, err = d.LoadPrices(); err != nil {
				return "", err
			}
		}
		if footer, err = readFooter(handle, d); err != nil {
			return "", err
		}
		// Closing the terminal fires the session's SessionEnd hook; the marker
		// tells it that this close writes the end event. It goes on any exit.
		release, err := markClosing(d.StateDir, id)
		if err != nil {
			return "", err
		}
		defer release()
	}
	if err := d.Orca.CloseTerminal(handle); err != nil && !isStale(err) {
		return "", err
	}
	handles, err := d.Orca.ListHandles()
	if err != nil {
		return "", err
	}
	if slices.Contains(handles, handle) {
		return "", fail.Envf("terminal %s is still open after close", handle)
	}
	if err := workspacemcp.Cleanup(d.StateDir, id); err != nil && d.Warn != nil {
		d.Warn("jitso: warning: could not clean up workspace MCP for " + id + ": " + err.Error())
	}
	line := "jitso: closed " + id + " (terminal " + handle + ")"
	if !l.Ended() {
		totals, err := readTokens(l, d)
		if err != nil {
			return "", err
		}
		var cost *registry.Cost
		var estimate usage.Estimate
		if totals != nil {
			estimate = prices.Cost(*totals)
			cost = &registry.Cost{AsOf: estimate.AsOf}
			if estimate.Known() {
				usd := estimate.USD
				cost.USD = &usd
			}
		}
		if err := record(l, footer, totals, cost, d); err != nil {
			return "", err
		}
		d.noteDraft(launches, l)
		if totals != nil {
			line += "\n" + TokensLine(totals) + "\n" + CostLine(estimate)
			if tree := treeLine(launches, l, cost); tree != "" {
				line += "\n" + tree
			}
		}
	}
	return line, nil
}

// markClosing writes the closing marker of launch id and returns the function
// that removes it.
func markClosing(stateDir, id string) (func(), error) {
	path := registry.ClosingPath(stateDir, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		return nil, err
	}
	return func() { _ = os.Remove(path) }, nil
}

// CostLine is the estimate line: the amount and the date of the prices, or why
// there is none.
func CostLine(e usage.Estimate) string {
	switch {
	case e.Known():
		return fmt.Sprintf("cost: ~US$ %.2f estimated at API list prices of %s (not your plan's bill)", e.USD, e.AsOf)
	case e.Missing != "":
		return "cost: unknown (no price for " + e.Missing + ")"
	}
	return "cost: unknown (the transcript records no model)"
}

// treeLine is the line for the tree of launch l, "" when l is alone in its
// tree or no ended launch has an estimate: the sum of the estimates of the
// ended launches, l (just ended, with cost) included, and how many launches
// are still running or ended without an estimate.
func treeLine(launches []registry.Launch, l *registry.Launch, cost *registry.Cost) string {
	root, _ := l.Launch.String("root")
	if root == "" {
		root = l.ID
	}
	sum, counted, running, without, members := 0.0, 0, 0, 0, 0
	for i := range launches {
		other := &launches[i]
		if r, _ := other.Launch.String("root"); r != root && other.ID != root {
			continue
		}
		members++
		switch {
		case other.ID == l.ID:
			if cost != nil && cost.USD != nil {
				sum += *cost.USD
				counted++
			} else {
				without++
			}
		case !other.Ended():
			running++
		default:
			if usd, ok := other.End.Number("tokens.usd_estimate"); ok {
				sum += usd
				counted++
			} else {
				without++
			}
		}
	}
	if members < 2 || counted == 0 {
		return ""
	}
	noun := "launches"
	if counted == 1 {
		noun = "launch"
	}
	line := fmt.Sprintf("tree %s: ~US$ %.2f over %d ended %s", root, sum, counted, noun)
	var notes []string
	if running > 0 {
		notes = append(notes, fmt.Sprintf("%d still running", running))
	}
	if without > 0 {
		notes = append(notes, fmt.Sprintf("%d without an estimate", without))
	}
	if len(notes) > 0 {
		line += " (" + strings.Join(notes, ", ") + ")"
	}
	return line
}

// closeCloud ends a cloud launch. It has no terminal and no transcript on this
// machine, so nothing is read or closed: the end event has null tokens, and
// the text says that only claude.ai/code stops the session and that its cost
// is not a figure jitso can read.
func closeCloud(l *registry.Launch, launches []registry.Launch, d Deps) (string, error) {
	where := "cloud session, address not captured"
	if url, ok := l.Launch.String("cloud.url"); ok && url != "" {
		where = "cloud session " + url
	}
	line := "jitso: closed " + l.ID + " (" + where + "); jitso cannot stop a cloud session: archive it at claude.ai/code"
	if l.Ended() {
		return line, nil
	}
	if err := record(l, footerText{}, nil, nil, d); err != nil {
		return "", err
	}
	d.noteDraft(launches, l)
	return line + "\ncost: not available for a cloud session (it counts against the plan's usage)", nil
}

// TokensLine is the line of the token counts.
func TokensLine(t *usage.Totals) string {
	return fmt.Sprintf("tokens: input %d, cache write %d, cache read %d, output %d (%d messages, %d subagent transcripts)",
		t.Input, t.CacheWrite, t.CacheRead, t.Output, t.Messages, t.SubagentFiles)
}

// readTokens sums the launch's transcript and every subagent transcript next
// to it. It returns nil when the launch has no transcript (silently, a launch
// run before a session id existed never has one), when the launch is of a
// harness other than Claude Code (silently: only the Claude Code transcript
// format is read; a line without a harness is a Claude Code launch) or when
// it cannot be read (with one warning): tokens never fail a close.
func readTokens(l *registry.Launch, d Deps) (*usage.Totals, error) {
	if h, ok := l.Launch.String("harness"); ok && h != "" && h != "claude" {
		return nil, nil
	}
	path, ok := l.Launch.String("transcript_path")
	if !ok || path == "" {
		return nil, nil
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	total, err := SumTranscript(path)
	if err != nil {
		if d.Warn != nil {
			d.Warn("jitso: warning: could not read the transcript " + path + ": " + err.Error())
		}
		return nil, nil
	}
	return &total, nil
}

// SumTranscript is the totals of the transcript at path plus every *.jsonl
// under <path without .jsonl>/subagents/, each counted in SubagentFiles. A
// subagent file that cannot be read is skipped; the transcript itself is the
// error.
func SumTranscript(path string) (usage.Totals, error) {
	total, err := sumFile(path)
	if err != nil {
		return usage.Totals{}, err
	}
	subs, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "*.jsonl"))
	for _, sub := range subs {
		part, err := sumFile(sub)
		if err != nil {
			continue
		}
		total.Add(part)
		total.SubagentFiles++
	}
	return total, nil
}

func sumFile(path string) (usage.Totals, error) {
	f, err := os.Open(path)
	if err != nil {
		return usage.Totals{}, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.IsDir() {
		return usage.Totals{}, errors.New("is a directory")
	}
	return usage.Sum(f)
}

// footerText is the screen of the terminal read before it was closed; Found is
// false for a terminal Orca reported as stale, which has no footer to save.
type footerText struct {
	Text  string
	Found bool
}

// readFooter reads the terminal's screen. A terminal that is already gone has
// no footer; any other error is returned.
func readFooter(handle string, d Deps) (footerText, error) {
	text, err := d.Orca.ReadScreen(handle)
	switch {
	case err == nil:
		return footerText{Text: text, Found: true}, nil
	case isStale(err):
		return footerText{}, nil
	}
	return footerText{}, err
}

// record saves the footer and appends the end event, once the terminal is
// confirmed gone. A launch with no footer still ends, with footer_path null.
func record(l *registry.Launch, footer footerText, totals *usage.Totals, cost *registry.Cost, d Deps) error {
	folder := filepath.Join(d.StateDir, "launches", l.ID)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	var footerPath *string
	if footer.Found {
		path := filepath.Join(folder, "footer.txt")
		if err := os.WriteFile(path, []byte(footer.Text+"\n"), 0o644); err != nil {
			return err
		}
		footerPath = &path
	}
	ended := d.Now()
	reportPath := ""
	if p := filepath.Join(folder, "report.md"); isFile(p) {
		reportPath = p
	}
	end := &registry.EndEvent{
		ReportPath:      reportPath,
		ID:              l.ID,
		TS:              jsonx.Time(ended),
		Source:          "jitso_close",
		OutcomeReported: "none",
		FooterPath:      footerPath,
		DurationS:       seconds(l.Launch, ended),
		Tokens:          &registry.Tokens{Totals: totals, Cost: cost},
	}
	// Read again under the lock: an end event that landed since close read the
	// registry (a worker_done, a hook of a crashed close's stale marker) wins,
	// and close writes none, so the log never holds two.
	if store, ok := d.Store.(appendFrom); ok {
		return store.AppendFrom(func(text []byte) registry.Record {
			if now, found := registry.Find(registry.Fold(registry.Parse(text)), l.ID); found && now.Ended() {
				return nil
			}
			return end
		})
	}
	return d.Store.Append(end)
}

// noteDraft prints the nudge to save a draft that was launched more than
// once, when a close just ended launch l. It stays silent for a launch of a
// saved build, for a draft launched once and for a draft whose file is gone
// (saved or discarded since): the registry names the layer of each launch
// (build_layer) and the file it read (build_file).
func (d Deps) noteDraft(launches []registry.Launch, l *registry.Launch) {
	if d.Warn == nil {
		return
	}
	isDraft := func(x *registry.Launch) bool {
		layer, _ := x.Launch.String("build_layer")
		return layer == "draft"
	}
	if !isDraft(l) {
		return
	}
	id, _ := l.Launch.String("build")
	if file, _ := l.Launch.String("build_file"); id == "" || (file != "" && !isFile(file)) {
		return
	}
	n := 0
	for i := range launches {
		if b, _ := launches[i].Launch.String("build"); b == id && isDraft(&launches[i]) {
			n++
		}
	}
	if n >= 2 {
		d.Warn(fmt.Sprintf("jitso: note: draft %s launched %d times; save it with jitso build save %s", id, n, id))
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isStale(err error) bool {
	var oe *orca.Error
	return errors.As(err, &oe) && oe.Code == orca.CodeHandleStale
}

// seconds is the whole seconds from the launch's ts to now, rounded like
// JavaScript's Math.round and never negative (a launch stamped in the future
// gets 0). A ts that does not parse gives 0.
func seconds(launch registry.Event, now time.Time) int64 {
	ts, _ := launch.String("ts")
	started, ok := registry.ParseTime(ts)
	if !ok {
		return 0
	}
	s := float64(now.UnixMilli()-started.UnixMilli()) / 1000
	return max(0, int64(math.Floor(s+0.5)))
}
