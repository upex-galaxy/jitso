package reap

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/upex-galaxy/jitso/internal/fail"
)

func TestWantsWorktrees(t *testing.T) {
	tests := []struct {
		args []string
		want bool
		code int
	}{
		{nil, false, 0},
		{[]string{"--run", "a"}, false, 0},
		{[]string{"--worktrees"}, true, 0},
		{[]string{"--worktrees", "--run", "a"}, false, 2},
		{[]string{"--run", "a", "--worktrees"}, false, 2},
		{[]string{"--worktrees", "--worktrees"}, false, 2},
		{[]string{"--worktrees", "x"}, false, 2},
	}
	for _, tt := range tests {
		got, err := WantsWorktrees(tt.args)
		if got != tt.want || fail.Code(err) != tt.code && !(err == nil && tt.code == 0) {
			t.Errorf("%v: got %v code %d", tt.args, got, fail.Code(err))
		}
		if tt.code == 2 && fail.Text(err) != "JITSO REJECTED: --worktrees takes no other flag" {
			t.Errorf("%v: text %q", tt.args, fail.Text(err))
		}
	}
}

func TestWorktreesGitFailureIsExit3(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	wt := filepath.Join(filepath.Dir(root), "wt")
	listing := "worktree " + root + "\nHEAD abc\nbranch refs/heads/main\n\nworktree " + wt + "\nHEAD abc\nbranch refs/heads/x\n"
	fail3 := func(failing string) Git {
		return func(dir string, args ...string) (string, bool, error) {
			if args[0] == "worktree" {
				return listing, true, nil
			}
			if args[0] == failing {
				return "", false, errors.New("boom")
			}
			return "", true, nil
		}
	}
	for _, step := range []string{"status", "rev-parse", "merge-base"} {
		h := newHarness(t, "", &fakeOrca{})
		_, err := Worktrees(WorktreeDeps{Store: h.store, Git: fail3(step), Primary: root, Real: func(p string) string { return p }})
		if fail.Code(err) != 3 || !strings.Contains(fail.Text(err), wt) {
			t.Errorf("%s: err %v", step, err)
		}
	}
	_, err := Worktrees(WorktreeDeps{Store: newHarness(t, "", &fakeOrca{}).store, Git: func(string, ...string) (string, bool, error) { return "", false, nil }, Primary: root, Real: func(p string) string { return p }})
	if fail.Code(err) != 3 {
		t.Errorf("list failure: %v", err)
	}
}

func TestWorktreesSkipsPrunable(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	gone := filepath.Join(filepath.Dir(root), "gone")
	listing := "worktree " + root + "\nHEAD a\n\nworktree " + gone + "\nHEAD a\nprunable gitdir file points to non-existent location\n"
	h := newHarness(t, "", &fakeOrca{})
	out, err := Worktrees(WorktreeDeps{Store: h.store, Primary: root, Real: func(p string) string { return p }, Git: func(string, ...string) (string, bool, error) { return listing, true, nil }})
	if err != nil || out != "worktrees: 0 idle, 0 in use" {
		t.Errorf("out %q err %v", out, err)
	}
}
