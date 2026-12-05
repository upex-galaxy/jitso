package doctor

import (
	"strings"
	"testing"

	"github.com/upex-galaxy/jitso/internal/settingsjson"
)

// A Claude Code registration whose shell group matches Bash only, as an earlier
// jitso wrote it, warns in both scopes.
func TestBashOnlyGuardWarnsAboutPowerShell(t *testing.T) {
	old := string(settingsjson.CodexFragment(settingsjson.Command))
	onPath := lookup(map[string]string{"jitso": "/usr/local/bin/jitso"})
	dir := fixture(t)
	put(t, dir, ".claude/settings.json", old)
	c, _ := checksFor(t, dir, map[string]int{tracked: 0})
	c.p.LookPath = onPath
	want(t, c.hooks(), Warn, "hooks", "(Bash, orca MCP) and SessionEnd in .claude/settings.json; the PowerShell tool is not guarded there (the matcher is Bash): run jitso setup hook")

	home := t.TempDir()
	put(t, home, ".claude/settings.json", old)
	got, guarded := checkHooksUser(Ports{GOOS: "windows", Home: home, LookPath: onPath}.withDefaults())
	want(t, got, Warn, "hooks-user", "the PowerShell tool is not guarded there (the matcher is Bash): run jitso setup hook --scope user")
	if !guarded || strings.Contains(got.Detail, "disableAllHooks") {
		t.Errorf("guarded %v: %s", guarded, got)
	}
}
