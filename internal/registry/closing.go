package registry

import (
	"os"
	"path/filepath"
	"time"
)

// ClosingFile is the marker jitso close keeps in the launch folder while it
// closes the launch's terminal: the SessionEnd hook that closing fires leaves
// the end event to close, which also has the token counts and the footer.
const ClosingFile = "closing"

// ClosingStaleAge is how old a marker may be before it is a crashed close's:
// the hook then writes the end event as it would without a marker, and reap
// still covers a launch nobody ended.
const ClosingStaleAge = 2 * time.Minute

// ClosingPath is the marker of launch id under the .jitso/ folder stateDir.
func ClosingPath(stateDir, id string) string {
	return filepath.Join(stateDir, "launches", id, ClosingFile)
}

// CloseInProgress reports whether jitso close is closing launch id: its marker
// exists and is younger than ClosingStaleAge at now.
func CloseInProgress(stateDir, id string, now time.Time) bool {
	info, err := os.Stat(ClosingPath(stateDir, id))
	if err != nil {
		return false
	}
	age := now.Sub(info.ModTime())
	return age < ClosingStaleAge
}
