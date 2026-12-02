package spec

import (
	"path/filepath"
	"strings"
	"testing"
)

func gitStepAction(t *testing.T, raw string) (*Action, error) {
	c, err := writeCase(t, "g", `{"id":"g","title":"t","steps":[`+raw+`]}`, nil)
	if err != nil {
		return nil, err
	}
	builtins := Vars{VarProject: "/stub/project", VarHome: "/stub/home", VarBin: "/stub/bin", VarJitso: "/stub/jitso"}
	x := c.Expand()[0]
	return x.Action(0, x.Bind(builtins))
}

func TestGitStep(t *testing.T) {
	good := []struct {
		name, raw, cwd string
		args           int
	}{
		{"args only", `{"git":{"args":["commit","--allow-empty"]},"expect":{"files":[{"path":".git"}]}}`, ".", 2},
		{"relative cwd", `{"git":{"args":["init","-q"],"cwd":"nested"}}`, "nested", 2},
		{"placeholder cwd", `{"git":{"args":["status"],"cwd":"{{HOME}}/repo"}}`, "/stub/home/repo", 1},
	}
	for _, g := range good {
		a, err := gitStepAction(t, g.raw)
		if err != nil || a.Kind != "git" || len(a.GitArgs) != g.args || filepath.Clean(a.GitCwd) != filepath.Clean(g.cwd) {
			t.Errorf("%s: %+v %v", g.name, a, err)
		}
	}
	bad := []struct{ name, raw, want string }{
		{"not an object", `{"git":["status"]}`, "git"},
		{"no args", `{"git":{}}`, "needs args"},
		{"empty args", `{"git":{"args":[]}}`, "must not be empty"},
		{"unknown key", `{"git":{"args":["x"],"env":{}}}`, "env"},
		{"cwd leaves", `{"git":{"args":["x"],"cwd":"../out"}}`, "leaves the project dir"},
		{"two kinds", `{"git":{"args":["x"]},"run":[]}`, "exactly one"},
		{"exit expectation", `{"git":{"args":["x"]},"expect":{"exit":0}}`, "expect.exit"},
	}
	for _, b := range bad {
		if _, err := gitStepAction(t, b.raw); err == nil || !strings.Contains(err.Error(), b.want) {
			t.Errorf("%s: %v, want %q", b.name, err, b.want)
		}
	}
}
