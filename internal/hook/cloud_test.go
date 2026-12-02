package hook

import "testing"

func TestQueuesCloudMessage(t *testing.T) {
	tests := []struct {
		args []string
		want bool
	}{
		{[]string{"-p", "hi", "--cloud", "session_01ABC"}, true},
		{[]string{"--print", "hi", "--cloud", "https://claude.ai/code/session_01ABC"}, true},
		{[]string{"-p", "hi", "--cloud=cse_01ABC"}, true},
		{[]string{"--output-format", "json", "-p", "hi", "--cloud", "session_01ABC"}, true},
		{[]string{"--cloud", "session_01ABC"}, false},
		{[]string{"-p", "hi", "--cloud", "do the thing"}, false},
		{[]string{"-p", "hi", "--cloud"}, false},
		{[]string{"-p", "hi"}, false},
		{[]string{"-p", "hi", "--cloud", "session_01ABC", "--cloud", "new"}, false},
		{[]string{"-p", "hi", "--cloud", "session_01ABC", "--resume", "x"}, false},
		{[]string{"-p", "hi", "--cloud", "session_01ABC", "--teleport=x"}, false},
		{[]string{"-p", "hi", "--cloud", "http://claude.ai/code/session_01ABC"}, false},
	}
	for _, tt := range tests {
		if got := queuesCloudMessage(tt.args); got != tt.want {
			t.Errorf("%q = %v, want %v", tt.args, got, tt.want)
		}
	}
	if !startsSession("claude", []string{"--cloud", "do it"}) {
		t.Error("claude --cloud <description> starts a session")
	}
	if startsSession("claude", []string{"-p", "hi", "--cloud", "session_01ABC"}) {
		t.Error("a message to a cloud session starts none")
	}
	if !startsSession("codex", []string{"-p", "hi", "--cloud", "session_01ABC"}) {
		t.Error("only claude has the exception")
	}
}
