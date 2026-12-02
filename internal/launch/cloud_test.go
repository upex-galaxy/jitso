package launch

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/upex-galaxy/jitso/internal/catalog"
)

// fakeGit answers by the first git word, with the replies of its table.
func fakeGit(answers map[string]string, failing ...string) GitRunner {
	return func(dir string, args ...string) (string, error) {
		key := strings.Join(args, " ")
		for _, f := range failing {
			if strings.HasPrefix(key, f) {
				return "", errors.New("git said no")
			}
		}
		for prefix, out := range answers {
			if strings.HasPrefix(key, prefix) {
				return out, nil
			}
		}
		return "", nil
	}
}

const sha = "0123456789abcdef0123456789abcdef01234567"

func pushedRepo() map[string]string {
	return map[string]string{
		"symbolic-ref":         "main",
		"config --get branch.": "origin",
		"config --get remote.": "https://github.com/x/y",
		"remote get-url":       "https://github.com/x/y",
		"rev-parse HEAD":       sha,
		"ls-remote":            sha + "\trefs/heads/main",
		"status --porcelain":   "",
	}
}

func TestCloudPreflight(t *testing.T) {
	t.Run("a pushed branch passes", func(t *testing.T) {
		g, warn, err := cloudPreflight("/p", false, fakeGit(pushedRepo()))
		if err != nil || len(warn) != 0 || g.Branch != "main" || g.Commit != sha || g.Unpushed {
			t.Errorf("%+v %v %v", g, warn, err)
		}
	})
	t.Run("changes to tracked files warn once", func(t *testing.T) {
		a := pushedRepo()
		a["status --porcelain"] = " M a\n M b"
		_, warn, err := cloudPreflight("/p", false, fakeGit(a))
		if err != nil || len(warn) != 1 || !strings.Contains(warn[0], "2 tracked files have uncommitted changes") {
			t.Errorf("%v %v", warn, err)
		}
	})
	t.Run("detached head, no remote and a remote that is not GitHub are refused", func(t *testing.T) {
		cases := map[string]func(map[string]string){
			"detached HEAD": func(a map[string]string) { a["symbolic-ref"] = "" },
			"has no remote": func(a map[string]string) { a["config --get branch."] = ""; delete(a, "remote"); a["remote"] = "" },
			"needs a GitHub": func(a map[string]string) {
				a["config --get remote."] = "https://u:p@git.example.invalid/x"
				a["remote get-url"] = "https://git.example.invalid/x"
			},
		}
		for want, edit := range cases {
			a := pushedRepo()
			edit(a)
			_, _, err := cloudPreflight("/p", false, fakeGit(a))
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v", want, err)
			}
			if err != nil && strings.Contains(err.Error(), "u:p") {
				t.Errorf("credentials in the message: %v", err)
			}
		}
	})
	t.Run("an unpushed branch is refused, or goes from the last pushed commit with --allow-unpushed", func(t *testing.T) {
		a := pushedRepo()
		a["rev-parse HEAD"] = "ffffffffffffffffffffffffffffffffffffffff"
		_, _, err := cloudPreflight("/p", false, fakeGit(a))
		if err == nil || !strings.Contains(err.Error(), "is not pushed") || !strings.Contains(err.Error(), "--allow-unpushed") {
			t.Errorf("refusal: %v", err)
		}
		g, _, err := cloudPreflight("/p", true, fakeGit(a))
		if err != nil || !g.Unpushed || g.Commit != sha {
			t.Errorf("allowed: %+v %v", g, err)
		}
		a["ls-remote"] = ""
		g, _, err = cloudPreflight("/p", true, fakeGit(a))
		if err != nil || !g.Unpushed || g.Commit != "" {
			t.Errorf("not on the remote: %+v %v", g, err)
		}
	})
	t.Run("a remote that cannot be asked is an error", func(t *testing.T) {
		if _, _, err := cloudPreflight("/p", false, fakeGit(pushedRepo(), "ls-remote")); err == nil || !strings.Contains(err.Error(), "could not ask") {
			t.Errorf("%v", err)
		}
	})
}

type screenOrca struct {
	Orca
	screens []string
	reads   int
}

func (s *screenOrca) ReadScreen(string) (string, error) {
	i := min(s.reads, len(s.screens)-1)
	s.reads++
	return s.screens[i], nil
}

func TestAwaitCloudURL(t *testing.T) {
	var slept time.Duration
	sleep := func(d time.Duration) { slept += d }
	o := &screenOrca{screens: []string{"Creating", "Created\nView: https://claude.ai/code/session_01XYZ"}}
	url, id, missing, found := awaitCloudURL(o, "h", time.Second, sleep)
	if !found || id != "session_01XYZ" || url != "https://claude.ai/code/session_01XYZ" || missing || o.reads != 2 {
		t.Errorf("%q %q %v %v reads %d", url, id, missing, found, o.reads)
	}
	o = &screenOrca{screens: []string{"Branch dev is not on GitHub\nstill waiting"}}
	slept = 0
	if _, _, missing, found := awaitCloudURL(o, "h", time.Second, sleep); found || !missing || slept < time.Second {
		t.Errorf("timeout: missing %v found %v slept %v", missing, found, slept)
	}
}

func TestCloudProblemsAndWait(t *testing.T) {
	b := &catalog.Build{SkillsFirst: []string{"user:a", "user:b", "plain"}, Shadowed: []string{"b"}, MCP: []string{"user:s", "cloud:c", "p"}, Subagents: []string{"x"}, ToolsSet: true, AgentsMD: "exclude"}
	got := strings.Join(cloudProblems(b), "|")
	for _, want := range []string{`user skill "user:a"`, `user mcp server "user:s"`, "subagents", "tools", "agents_md: exclude"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "user:b") || strings.Contains(got, "cloud:c") {
		t.Errorf("a shadowed skill and a connector are no problem: %q", got)
	}
	env := func(v string) func(string) (string, bool) {
		return func(string) (string, bool) { return v, v != "" }
	}
	if cloudURLWait(env("")) != DefaultCloudURLTimeout || cloudURLWait(env("0")) != DefaultCloudURLTimeout || cloudURLWait(env("x")) != DefaultCloudURLTimeout {
		t.Error("an unset or bad value is the default")
	}
	if cloudURLWait(env("5")) != 5*time.Second {
		t.Error("5 is 5 seconds")
	}
}
