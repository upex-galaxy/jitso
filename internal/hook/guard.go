package hook

import (
	"regexp"
	"strings"

	"github.com/upex-galaxy/jitso/internal/card"
)

var orcaTool = regexp.MustCompile(`^mcp__.*orca.*__`)

// Guard is what the guard advises on in a PreToolUse payload: only what starts
// an agent outside jitso (an orca launch verb, an orca MCP tool that starts an
// agent, or a harness run as a program of its own), the zero Denial when it
// has nothing to say (the guard then stays silent). The guard never blocks:
// RunGuard emits an allow decision with an advisory message suggesting jitso
// launch. Bash and PowerShell commands are judged command by command, each with
// its own syntax; the tools of an MCP server whose name contains orca by tool
// name and arguments. Every other tool, and any field of the wrong type, passes
// silently.
// IsAntigravityInput reports whether input uses Antigravity's camelCase
// PreToolUse payload shape (a toolCall object).
func IsAntigravityInput(input map[string]any) bool {
	_, ok := input["toolCall"].(map[string]any)
	return ok
}

func (l Launcher) Guard(input map[string]any) Denial {
	if tc, ok := input["toolCall"].(map[string]any); ok {
		name, _ := text(tc["name"])
		args := tc["args"]
		if name == "run_command" {
			command, ok := text(field(args, "CommandLine"))
			if !ok {
				return Denial{}
			}
			return l.BashDenial(command)
		}
		return Denial{Verb: mcpVerb(name, args)}
	}
	name, _ := text(input["tool_name"])
	if name == "Bash" || name == "PowerShell" {
		command, ok := text(field(input["tool_input"], "command"))
		switch {
		case !ok:
			return Denial{}
		case name == "PowerShell":
			return l.powerShellDenial(command)
		}
		return l.BashDenial(command)
	}
	return Denial{Verb: mcpVerb(name, input["tool_input"])}
}

// GuardVerb is the verb of Guard, "" when the payload is allowed.
func (l Launcher) GuardVerb(input map[string]any) string {
	return l.Guard(input).Verb
}

// Reason is the deny text of the denial; packageJSON is the project's
// package.json (empty when it has none), which decides how the launcher is
// spelled.
func (d Denial) Reason(packageJSON []byte) string {
	if directHarnesses[d.Verb] {
		return HarnessReason(LaunchWord(packageJSON), d.Verb)
	}
	return GuardReason(LaunchWord(packageJSON), d.Verb)
}

// mcpVerb judges one tool of an orca MCP server.
func mcpVerb(name string, args any) string {
	if !orcaTool.MatchString(name) {
		return ""
	}
	tool := name[strings.LastIndex(name, "__")+2:]
	switch tool {
	case "start_worker":
		return "orca-bridge start_worker"
	case "create_worktree":
		if truthy(field(args, "agent")) {
			return "orca-bridge create_worktree with an agent"
		}
	case "create_terminal":
		if agent, ok := text(field(args, "agent")); ok && harnesses[agent] {
			return "orca-bridge create_terminal with a harness"
		}
	}
	return ""
}

// truthy is JavaScript truthiness for a decoded JSON value.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	}
	return true
}

// LauncherWord is the command another session runs jitso with in a project:
// `bun run jitso` when its package.json declares a `jitso` script that is not
// blank (the binary is not on PATH there), else `jitso`. The card decides the
// same way (card.DeclaresJitsoScript).
func LauncherWord(packageJSON []byte) string {
	if card.DeclaresJitsoScript(packageJSON) {
		return "bun run jitso"
	}
	return "jitso"
}

// LaunchWord is the launch command of LauncherWord. It is the launcher word of
// the advisory reason; the cases pin the "(advisory: ...)" tail.
func LaunchWord(packageJSON []byte) string {
	return LauncherWord(packageJSON) + " launch"
}

// GuardReason is the advisory text: it suggests launching through jitso while
// letting the command proceed, and names the verb that triggered the notice.
func GuardReason(launchWord, verb string) string {
	return "JITSO advisory: consider launching workers with " + launchWord +
		" --build <id> --brief <file> --mode fleet --run <run> [--worktree <sel>]" +
		" so the session gets a build card and a launch log entry." +
		" (advisory: " + verb + ")"
}

// HarnessReason is the advisory text for a harness run as a program of its own:
// it suggests starting the harness through jitso launch while letting the call
// proceed. name is claude, codex, opencode or pi.
func HarnessReason(launchWord, name string) string {
	return "JITSO advisory: consider starting " + name + " through " + launchWord +
		" --build <id> --brief <file> --mode <mode>" +
		" so the session gets a build card and a launch log entry." +
		" (advisory: " + name + ")"
}
