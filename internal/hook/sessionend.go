package hook

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"time"

	"github.com/upex-galaxy/jitso/internal/jsonx"
	"github.com/upex-galaxy/jitso/internal/registry"
)

// EndedBy is the end event a SessionEnd hook owes for sessionID, nil when it
// owes none: the registry text names no launch of that session, or that launch
// already has an end event. Lines are read raw, as the earlier hook did: a
// line that is not JSON is skipped, and a line a strict reader would call
// invalid (an `end` with a source this version never writes) still counts as
// the launch's end. A line whose `v` is not the current schema version is
// skipped like every reader skips it: a v1 launch is not a launch, and an end
// event for it would be an orphan no reader sees.
func EndedBy(registryText []byte, sessionID string, now time.Time) *registry.EndEvent {
	if sessionID == "" {
		return nil
	}
	var launch map[string]any
	ended := map[string]bool{}
	for _, line := range bytes.Split(registryText, []byte("\n")) {
		var event map[string]any
		if json.Unmarshal(line, &event) != nil || event["v"] != float64(registry.Version) {
			continue
		}
		switch event["event"] {
		case "launch":
			if event["session_id"] == sessionID {
				launch = event
			}
		case "end":
			if id, ok := event["id"].(string); ok {
				ended[id] = true
			}
		}
	}
	id, _ := launch["id"].(string)
	if launch == nil || ended[id] {
		return nil
	}
	return &registry.EndEvent{
		ID:              id,
		TS:              jsonx.Time(now),
		Source:          "session_end_hook",
		OutcomeReported: "none",
		DurationS:       durationSeconds(launch["ts"], now),
	}
}

// durationSeconds is max(0, round((now - ts) / 1 s)); an unreadable ts is 0.
func durationSeconds(ts any, now time.Time) int64 {
	s, _ := ts.(string)
	started, ok := registry.ParseTime(s)
	if !ok {
		return 0
	}
	return int64(math.Max(0, math.Round(now.Sub(started).Seconds())))
}

// EndLaunch writes the end event of sessionID's launch to store, when its
// registry exists and holds one to write. The registry is read again under the
// lock, so two hooks of one session (the launch's guard and the one its
// repository registers) write it once. A missing registry is no work, and
// store failures are the caller's to swallow: a registry problem must not
// break the closing of a session.
func EndLaunch(store *registry.FileStore, sessionID string, now time.Time) error {
	data, err := os.ReadFile(store.Path())
	if err != nil || EndedBy(data, sessionID, now) == nil {
		return nil
	}
	return store.AppendFrom(func(data []byte) registry.Record {
		end := EndedBy(data, sessionID, now)
		// jitso close is closing this launch's terminal: that is what fired
		// this hook, and close writes the end event.
		if end != nil && registry.CloseInProgress(store.Dir, end.ID, now) {
			return nil
		}
		if end != nil {
			return end
		}
		return nil
	})
}
