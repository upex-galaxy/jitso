package fail

import (
	"strings"
	"testing"
)

func TestUnknownArgument(t *testing.T) {
	tests := []struct {
		word string
		hint bool
	}{
		{"--bogus", false},
		{"two words", false},
		{"--build x --brief y", true},
		{"--a\tb", true},
	}
	for _, tt := range tests {
		got := Text(UnknownArgument(tt.word))
		want := RejectedPrefix + `unknown argument "` + tt.word + `"`
		if !strings.HasPrefix(got, want) || strings.HasSuffix(got, SeveralFlagsHint) != tt.hint {
			t.Errorf("UnknownArgument(%q) = %q", tt.word, got)
		}
		if Code(UnknownArgument(tt.word)) != CodeRejected {
			t.Errorf("code of %q", tt.word)
		}
	}
}
