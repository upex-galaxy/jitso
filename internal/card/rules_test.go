package card

import (
	"strings"
	"testing"
)

func TestRules(t *testing.T) {
	const (
		dir    = "/p/.jitso/launches/L1"
		head   = "## JITSO rules\n"
		launch = "Prefer starting other agent sessions with the card's `launch:` line."
		budget = " The card's budget is your ceiling: near it, stop and report."
		direct = "Load the card's skills before any other work. You may ask the human. Write your final report to `" + dir + "/report.md` and say its path in your last message."
		fleet  = "Load the card's skills before any other work. Never ask a human. Questions go as `orca orchestration ask`; write your final report to `" + dir + "/report.md`, then send one `worker_done` (outcome, files, `--report-path`) whose body is at most three sentences. `SendMessage` is for talking to peers, never for questions or the final report."
		edit   = "Never hand-edit `.jitso/launches.jsonl` or `.jitso/launches/`, except `report.md` in your own launch folder."
		unread = "If a file this brief names cannot be read, send an `orca orchestration ask` to the session that launched you at once; never end your turn silently."
		comms  = "Find another session with `jitso fleet` (read only); your own row is the one with your launch id, marked (you)." +
			"\nBetween two Claude Code sessions use `SendMessage` to the session name, then run `jitso link <your launch id> <peer>`; otherwise use `orca orchestration send --to <handle> --from \"$ORCA_TERMINAL_HANDLE\" --subject <s> --body <b>`. If a `SendMessage` is held, declined or not delivered, send it again with `orca orchestration send`." +
			"\nYour handle is `$ORCA_TERMINAL_HANDLE` (echo it once to put it in a message): put it and your session name in every message, so the peer can answer with `orca orchestration reply --id <msg_id> --body <b>`."
	)
	tests := []struct {
		name      string
		mode      string
		hasBudget bool
		want      string
		newlines  int
	}{
		{"direct with a budget", "direct", true, head + launch + budget + "\n" + direct + "\n" + edit + "\n" + comms, 6},
		{"direct without a budget", "direct", false, head + launch + "\n" + direct + "\n" + edit + "\n" + comms, 6},
		{"fleet with a budget", "fleet", true, head + launch + budget + "\n" + fleet + "\n" + edit + "\n" + unread + "\n" + comms, 7},
		{"fleet without a budget", "fleet", false, head + launch + "\n" + fleet + "\n" + edit + "\n" + unread + "\n" + comms, 7},
		{"any other mode is the fleet text", "", true, head + launch + budget + "\n" + fleet + "\n" + edit + "\n" + unread + "\n" + comms, 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Rules(tt.mode, tt.hasBudget, dir)
			if got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
			if n := strings.Count(got, "\n"); n != tt.newlines {
				t.Errorf("%d newlines, want %d", n, tt.newlines)
			}
			for _, bad := range []string{"Load first", "ROUTE-SCOPE:", "\u2013", "\u2014", "<your handle>"} {
				if strings.Contains(got, bad) {
					t.Errorf("contains %q", bad)
				}
			}
		})
	}
}

func TestRulesCloud(t *testing.T) {
	got := RulesCloud("L1", true)
	for _, want := range []string{"## JITSO rules\nYou run in a Claude Code cloud session started by JITSO launch L1;", "The card's budget is your ceiling", "else a new branch jitso/L1", "End with your report as your last message"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(RulesCloud("L1", false), "budget") || strings.Contains(got, "orca orchestration") {
		t.Error("no budget sentence without a budget, and no Orca in the cloud")
	}
	if n := strings.Count(RulesCloud("L1", false), "\n"); n != 6 {
		t.Errorf("%d newlines", n)
	}
}
