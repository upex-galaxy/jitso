package card

import "strings"

// Communication is the three lines about reaching another session that close
// every rules text: how to find a peer, how to send (and, after a SendMessage,
// which leaves no trace jitso can read, how to record it), how to answer. The
// text is fixed and the same in both modes. The session's own Orca handle is
// the variable ORCA_TERMINAL_HANDLE that Orca sets in its terminals, so no
// text has to be written into the brief after the terminal exists.
var Communication = []string{
	"Find another session with `jitso fleet` (read only); your own row is the one with your launch id, marked (you).",
	"Between two Claude Code sessions use `SendMessage` to the session name, then run `jitso link <your launch id> <peer>`; otherwise use `orca orchestration send --to <handle> --from \"$ORCA_TERMINAL_HANDLE\" --subject <s> --body <b>`. If a `SendMessage` is held, declined or not delivered, send it again with `orca orchestration send`.",
	"Your handle is `$ORCA_TERMINAL_HANDLE` (echo it once to put it in a message): put it and your session name in every message, so the peer can answer with `orca orchestration reply --id <msg_id> --body <b>`.",
}

// RulesCloud is the rules text of a cloud launch: the same heading and a
// different body, because jitso, Orca and this machine's files are not in the
// cloud session. hasBudget adds the sentence that names the card's budget as
// the ceiling. It is pure.
func RulesCloud(id string, hasBudget bool) string {
	lines := []string{
		"## JITSO rules",
		"You run in a Claude Code cloud session started by JITSO launch " + id + "; jitso, Orca and this machine's files are not here.",
		"Never start another agent session.",
	}
	if hasBudget {
		lines = append(lines, "The card's budget is your ceiling: near it, stop and report.")
	}
	return strings.Join(append(lines,
		"Load the card's skills before any other work; a skill that is not in the repository is not here: say so and go on without it.",
		"The human may answer at claude.ai/code but is not watching: decide inside your brief and record each decision in your report.",
		"Commit only to the branch your brief names (else a new branch jitso/"+id+") and push it; never push the default branch.",
		"End with your report as your last message: summary, branch and commits, decisions, verification, left open.",
	), "\n")
}

// ReportFile is the name of the file a session writes its final report to, in
// its own launch folder.
const ReportFile = "report.md"

// Rules is the JITSO rules text a launch appends to the end of brief.md: a
// heading, the rules and the three Communication lines, joined with "\n",
// without a trailing newline. mode "direct" gives the direct text (the session
// may ask the human); any other value gives the fleet text (the session
// reports to the session that launched it). hasBudget adds the sentence that
// names the card's budget as the ceiling. launchDir is the absolute launch
// folder, which holds the report file. It is pure.
func Rules(mode string, hasBudget bool, launchDir string) string {
	launch := "Prefer starting other agent sessions with the card's `launch:` line."
	if hasBudget {
		launch += " The card's budget is your ceiling: near it, stop and report."
	}
	report := "`" + launchDir + "/" + ReportFile + "`"
	skills := "Load the card's skills before any other work. "
	if mode == "direct" {
		skills += "You may ask the human. Write your final report to " + report + " and say its path in your last message."
	} else {
		skills += "Never ask a human. Questions go as `orca orchestration ask`; write your final report to " + report + ", then send one `worker_done` (outcome, files, `--report-path`) whose body is at most three sentences. `SendMessage` is for talking to peers, never for questions or the final report."
	}
	lines := []string{
		"## JITSO rules",
		launch,
		skills,
		"Never hand-edit `.jitso/launches.jsonl` or `.jitso/launches/`, except `" + ReportFile + "` in your own launch folder.",
	}
	if mode != "direct" {
		lines = append(lines, "If a file this brief names cannot be read, send an `orca orchestration ask` to the session that launched you at once; never end your turn silently.")
	}
	return strings.Join(append(lines, Communication...), "\n")
}
