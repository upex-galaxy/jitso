package reap

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/upex-galaxy/jitso/internal/fail"
	"github.com/upex-galaxy/jitso/internal/registry"
)

// WorktreesFlag is the one flag of the listing mode; it takes no other.
const WorktreesFlag = "--worktrees"

// WantsWorktrees reports whether args ask for the listing mode. The flag has
// to be the whole call: with any other argument it is a rejection (exit 2).
func WantsWorktrees(args []string) (bool, error) {
	has := false
	for _, a := range args {
		if a == WorktreesFlag {
			has = true
		}
	}
	if !has {
		return false, nil
	}
	if len(args) != 1 {
		return false, fail.Rejected(WorktreesFlag + " takes no other flag")
	}
	return true, nil
}

// Git runs git in dir and returns its stdout and whether it exited 0. err is
// set when git could not run or ended in a way that is not a plain exit code.
type Git func(dir string, args ...string) (stdout string, ok bool, err error)

// ExecGit is the Git that runs the git on PATH. It takes no optional lock, so
// reading a status never writes the index.
func ExecGit(dir string, args ...string) (string, bool, error) {
	cmd := exec.Command("git", append([]string{"--no-optional-locks", "-C", dir}, args...)...)
	out, err := cmd.Output()
	if err == nil {
		return string(out), true, nil
	}
	if _, isExit := err.(*exec.ExitError); isExit {
		return string(out), false, nil
	}
	return "", false, err
}

// WorktreeDeps is what Worktrees needs from the outside.
type WorktreeDeps struct {
	Store registry.Store
	Git   Git
	// Primary is the primary checkout of the project.
	Primary string
	// Real resolves symlinks of a path (project.Real).
	Real func(string) string
}

// Worktrees is `jitso reap --worktrees`: one line per linked worktree of the
// project that no open launch uses, sorted by path, then a summary. It deletes
// nothing and writes nothing. A worktree whose folder is gone (git marks it
// prunable) is skipped: git can say nothing about its state.
func Worktrees(d WorktreeDeps) (string, error) {
	listing, ok, err := d.Git(d.Primary, "worktree", "list", "--porcelain")
	if err != nil || !ok {
		return "", fail.Env("jitso: git worktree list failed in " + d.Primary)
	}
	launches, err := registry.ReadLaunches(d.Store)
	if err != nil {
		return "", err
	}
	norm := func(p string) string { return filepath.Clean(d.Real(p)) }
	primary := norm(d.Primary)

	open := map[string]bool{}
	last := map[string]string{}
	for _, l := range launches {
		for _, p := range launchFolders(l) {
			p = norm(p)
			last[p] = l.ID
			if !l.Ended() {
				open[p] = true
			}
		}
	}

	var paths []string
	for _, block := range strings.Split(strings.ReplaceAll(listing, "\r\n", "\n"), "\n\n") {
		path, prunable := "", false
		for _, line := range strings.Split(block, "\n") {
			if p, ok := strings.CutPrefix(line, "worktree "); ok {
				path = p
			}
			if line == "prunable" || strings.HasPrefix(line, "prunable ") {
				prunable = true
			}
		}
		if path == "" || prunable || norm(path) == primary {
			continue
		}
		paths = append(paths, norm(path))
	}
	sort.Strings(paths)

	var lines []string
	inUse := 0
	for _, p := range paths {
		if open[p] {
			inUse++
			continue
		}
		state, err := worktreeState(d.Git, p)
		if err != nil {
			return "", err
		}
		since := "no launch"
		if id, ok := last[p]; ok {
			since = "last launch " + id
		}
		lines = append(lines, fmt.Sprintf("idle worktree: %s (%s, %s)", p, state, since))
	}
	lines = append(lines, fmt.Sprintf("worktrees: %d idle, %d in use", len(lines), inUse))
	return strings.Join(lines, "\n"), nil
}

// launchFolders are the folders a launch ran in: its cwd and the folder of
// its recorded worktree selector (path:<P> or id:<id>::<P>).
func launchFolders(l registry.Launch) []string {
	var out []string
	if c, ok := l.Launch.String("cwd"); ok && c != "" {
		out = append(out, c)
	}
	if w, ok := l.Launch.String("worktree"); ok {
		if p, ok := strings.CutPrefix(w, "path:"); ok {
			w = p
		} else if strings.HasPrefix(w, "id:") {
			_, p, found := strings.Cut(w, "::")
			if !found {
				return out
			}
			w = p
		} else {
			return out
		}
		if filepath.IsAbs(w) {
			out = append(out, w)
		}
	}
	return out
}

// worktreeState is dirty (uncommitted changes), else unpushed (HEAD not in its
// upstream, or no upstream), else clean.
func worktreeState(git Git, dir string) (string, error) {
	status, ok, err := git(dir, "status", "--porcelain")
	if err != nil || !ok {
		return "", fail.Env("jitso: git status failed in " + dir)
	}
	if strings.TrimSpace(status) != "" {
		return "dirty", nil
	}
	if _, ok, err := git(dir, "rev-parse", "--verify", "-q", "@{upstream}"); err != nil {
		return "", fail.Env("jitso: git rev-parse failed in " + dir)
	} else if !ok {
		return "unpushed", nil
	}
	_, contained, err := git(dir, "merge-base", "--is-ancestor", "HEAD", "@{upstream}")
	if err != nil {
		return "", fail.Env("jitso: git merge-base failed in " + dir)
	}
	if !contained {
		return "unpushed", nil
	}
	return "clean", nil
}
