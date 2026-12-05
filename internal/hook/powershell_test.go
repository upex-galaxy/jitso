package hook

import (
	"slices"
	"strings"
	"testing"
)

func TestLexPowerShell(t *testing.T) {
	tests := []struct {
		line string
		want []string // each command's words joined by |, a call marked by &
	}{
		{"a; b | c || d && e &\nf", []string{"a", "b", "c", "d", "e", "f"}},
		{`& "C:\x\claude.exe" -p hi`, []string{`&C:\x\claude.exe|-p|hi`}},
		{"cl`aude `\n-p", []string{"claude|-p"}},
		{"cl`aude `\r\n-p", []string{"claude|-p"}},
		{"'it''s' \"a`\"b\"\"c\"", []string{`it's|a"b"c`}},
		{`$x = "claude"`, []string{"$x|=|claude"}},
		{`$x+="claude"`, []string{"$x|=|claude"}},
		{`$x = & "claude"`, []string{"$x|=", "&claude"}},
		{"x 2>&1 # claude", []string{"x|2>&1"}},
		{"<# claude\n #> x", []string{"x"}},
		{"${env:A B} y", []string{"${env:A B}|y"}},
		{"if ($a) { claude }", []string{"if", "$a", "claude"}},
		{"@'\nclaude; x\n'@ | y", []string{"\nclaude; x", "y"}},
		{`"$(claude -p)"`, []string{"claude|-p", "$(claude -p)"}},
	}
	for _, tt := range tests {
		cmds, ok := lexPowerShell(tt.line)
		if !ok {
			t.Errorf("%q does not lex", tt.line)
			continue
		}
		var got []string
		for _, c := range cmds {
			var words []string
			for _, w := range c.words {
				words = append(words, w.text)
			}
			s := strings.Join(words, "|")
			if c.called {
				s = "&" + s
			}
			got = append(got, s)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%q: got %q, want %q", tt.line, got, tt.want)
		}
	}
	for _, bad := range []string{`"open`, "'open", "<# open", "@'\nopen", `"$(open"`, strings.Repeat(`"$(`, maxNest+1)} {
		if _, ok := lexPowerShell(bad); ok {
			t.Errorf("%q lexes", bad)
		}
	}
}

func TestPowerShellDenial(t *testing.T) {
	tests := map[string]string{
		`claude "unterminated`:                               "claude",
		`C:\x\claude.exe -p "unterminated`:                   "claude",
		"start claude":                                       "claude",
		"Start-Process -Wait -WorkingDirectory C:\\x claude": "claude",
		"Start-Process claude -ArgumentList '-p', 'hi'":      "claude",
		"Start-Process claude -Args --version":               "",
		"Start-Process":                                      "",
		`"claude"`:                                           "",
		`& "claude"`:                                         "claude",
		`$x = & 'claude'`:                                    "claude",
		`cmd /c "claude -p"`:                                 "claude",
		"pwsh -File x.ps1 -c claude":                         "",
		"pwsh -c \"pwsh -c 'claude'\"":                       "claude",
	}
	for line, want := range tests {
		if got := (Launcher{}).powerShellDenial(line).Verb; got != want {
			t.Errorf("%q: denied %q, want %q", line, got, want)
		}
	}
}

func TestNameOfWindowsPrograms(t *testing.T) {
	for word, want := range map[string]string{
		`C:\Users\x\claude.exe`:    "claude",
		`c:\x\Claude.CMD`:          "claude",
		`\\server\share\codex.bat`: "codex",
		"claude.ps1":               "claude",
		"./claude.exe":             "claude",
		`c\laude`:                  "claude",
		".exe":                     ".exe",
		"claude.md":                "claude.md",
	} {
		if got := Name(word); got != want {
			t.Errorf("Name(%q) = %q, want %q", word, got, want)
		}
	}
}
