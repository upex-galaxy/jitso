package hook

import (
	"slices"
	"strings"
)

// The guard reads the command of Claude Code's PowerShell tool, and the command
// line a powershell, pwsh or cmd /c word carries, with the syntax of
// PowerShell: not the whole language, only what decides which programs run.

// psWord is one word of a lexed PowerShell command.
type psWord struct {
	// text is the word with its quotes removed; a $( ) inside quotes keeps its
	// source text.
	text string
	// quoted is true when the word starts with a quote: as the first word of a
	// command it is a string expression, unless a call operator runs it.
	quoted bool
}

// psCommand is one command of a lexed PowerShell line.
type psCommand struct {
	words []psWord
	// called is true after the call operator &.
	called bool
}

type psLexer struct {
	s    string
	pos  int
	nest int
	out  *[]psCommand
}

// lexPowerShell splits a PowerShell line into its commands, cut at ; | || &&
// newline, a trailing &, parentheses and braces outside quotes, with the
// commands of every $( ) inside a double-quoted part as commands of their own.
// & at the start of a command (or of the value of an assignment) is the call
// operator. The backtick escapes and, before a line end, continues the line; a
// backslash is an ordinary character. Comments are dropped and a here-string is
// one quoted word. ok is false when the line does not parse: an unterminated
// quote, here-string, comment or substitution, or nesting deeper than maxNest.
func lexPowerShell(line string) (cmds []psCommand, ok bool) {
	lx := &psLexer{s: line, out: &cmds}
	if !lx.list(false) {
		return nil, false
	}
	return cmds, true
}

// at is the byte at offset i from the position, 0 past the end.
func (lx *psLexer) at(i int) byte {
	if lx.pos+i < len(lx.s) {
		return lx.s[lx.pos+i]
	}
	return 0
}

// list reads commands up to the end of the string or, when inSub, up to the )
// that closes a substitution (consumed).
func (lx *psLexer) list(inSub bool) bool {
	var cur psCommand
	var b strings.Builder
	inWord, quoted := false, false
	depth := 0
	endWord := func() {
		if inWord {
			cur.words = append(cur.words, psWord{text: b.String(), quoted: quoted})
		}
		b.Reset()
		inWord, quoted = false, false
	}
	endCommand := func() {
		endWord()
		if len(cur.words) > 0 {
			*lx.out = append(*lx.out, cur)
		}
		cur = psCommand{}
	}
	open := func() {
		if !inWord {
			inWord, quoted = true, true
		}
	}
	for lx.pos < len(lx.s) {
		switch c := lx.s[lx.pos]; {
		case c == '\n' || c == ';' || c == '|':
			endCommand()
			lx.pos++
		case c == ' ' || c == '\t' || c == '\r' || c == '\v' || c == '\f':
			endWord()
			lx.pos++
		case c == '&':
			switch {
			case inWord && (strings.HasSuffix(b.String(), ">") || strings.HasSuffix(b.String(), "<")):
				b.WriteByte(c)
				lx.pos++
			case lx.at(1) == '&':
				endCommand()
				lx.pos += 2
			default:
				endWord()
				n := len(cur.words)
				call := n == 0 || cur.words[n-1] == psWord{text: "="}
				endCommand()
				cur.called = call
				lx.pos++
			}
		case c == '(':
			endCommand()
			depth++
			lx.pos++
		case c == ')':
			endCommand()
			lx.pos++
			switch {
			case depth > 0:
				depth--
			case inSub:
				return true
			}
		case c == '{' || c == '}':
			endCommand()
			lx.pos++
		case c == '$' && lx.at(1) == '{':
			end := strings.IndexByte(lx.s[lx.pos:], '}')
			if end < 0 {
				return false
			}
			b.WriteString(lx.s[lx.pos : lx.pos+end+1])
			inWord = true
			lx.pos += end + 1
		case c == '=' && len(cur.words) == 0 && !quoted && strings.HasPrefix(b.String(), "$"):
			// An assignment: the = is a word of its own, so the value is read
			// as the command or the expression it is.
			name := strings.TrimRight(b.String(), "+-*/%?")
			b.Reset()
			b.WriteString(name)
			endWord()
			cur.words = append(cur.words, psWord{text: "="})
			lx.pos++
		case c == '#' && !inWord:
			if end := strings.IndexByte(lx.s[lx.pos:], '\n'); end >= 0 {
				lx.pos += end
			} else {
				lx.pos = len(lx.s)
			}
		case c == '<' && lx.at(1) == '#' && !inWord:
			end := strings.Index(lx.s[lx.pos+2:], "#>")
			if end < 0 {
				return false
			}
			lx.pos += end + 4
		case c == '@' && (lx.at(1) == '\'' || lx.at(1) == '"') && lx.startsHereString():
			open()
			if !lx.hereString(&b) {
				return false
			}
		case c == '\'':
			open()
			if !lx.single(&b) {
				return false
			}
		case c == '"':
			open()
			if !lx.double(&b) {
				return false
			}
		case c == '`':
			switch {
			case lx.at(1) == '\n':
				endWord()
				lx.pos += 2
			case lx.at(1) == '\r' && lx.at(2) == '\n':
				endWord()
				lx.pos += 3
			case lx.pos+1 < len(lx.s):
				b.WriteByte(lx.s[lx.pos+1])
				inWord = true
				lx.pos += 2
			default:
				lx.pos++
			}
		default:
			b.WriteByte(c)
			inWord = true
			lx.pos++
		}
	}
	endCommand()
	return !inSub
}

// single reads a single-quoted part from its opening quote, where a doubled
// quote is one quote.
func (lx *psLexer) single(b *strings.Builder) bool {
	lx.pos++
	for lx.pos < len(lx.s) {
		c := lx.s[lx.pos]
		switch {
		case c == '\'' && lx.at(1) == '\'':
			b.WriteByte(c)
			lx.pos += 2
		case c == '\'':
			lx.pos++
			return true
		default:
			b.WriteByte(c)
			lx.pos++
		}
	}
	return false
}

// double reads a double-quoted part from its opening quote: the backtick
// escapes, "" is one quote and $( ) runs.
func (lx *psLexer) double(b *strings.Builder) bool {
	lx.pos++
	for lx.pos < len(lx.s) {
		c := lx.s[lx.pos]
		switch {
		case c == '`' && lx.pos+1 < len(lx.s):
			b.WriteByte(lx.s[lx.pos+1])
			lx.pos += 2
		case c == '"' && lx.at(1) == '"':
			b.WriteByte(c)
			lx.pos += 2
		case c == '"':
			lx.pos++
			return true
		case c == '$' && lx.at(1) == '(':
			if !lx.substitution(b) {
				return false
			}
		default:
			b.WriteByte(c)
			lx.pos++
		}
	}
	return false
}

// substitution reads $( ) from its first byte: the commands inside are lexed
// with the rest, and the word keeps the source text.
func (lx *psLexer) substitution(b *strings.Builder) bool {
	if lx.nest >= maxNest {
		return false
	}
	from := lx.pos
	lx.pos += 2
	lx.nest++
	ok := lx.list(true)
	lx.nest--
	if ok {
		b.WriteString(lx.s[from:lx.pos])
	}
	return ok
}

// startsHereString reports whether the @' or @" at the position opens a
// here-string: nothing but blanks follows it on its line.
func (lx *psLexer) startsHereString() bool {
	rest := strings.TrimLeft(lx.s[lx.pos+2:], " \t\r")
	return strings.HasPrefix(rest, "\n")
}

// hereString reads a here-string from its @: the body ends at a line that
// starts with the matching quote and @. The $( ) of a double-quoted one run.
func (lx *psLexer) hereString(b *strings.Builder) bool {
	quote := lx.at(1)
	lx.pos += strings.IndexByte(lx.s[lx.pos:], '\n')
	end := strings.Index(lx.s[lx.pos:], "\n"+string(quote)+"@")
	if end < 0 {
		return false
	}
	end += lx.pos
	for lx.pos < end {
		if quote == '"' && lx.s[lx.pos] == '$' && lx.at(1) == '(' {
			if !lx.substitution(b) {
				return false
			}
			continue
		}
		b.WriteByte(lx.s[lx.pos])
		lx.pos++
	}
	// A substitution may have read past the closing line.
	if lx.pos != end {
		return false
	}
	lx.pos += 3
	return true
}

// psName is how a PowerShell word reads when it is matched against a program
// name: Name, with the backslash as a path separator.
func psName(word string) string {
	return Name(strings.ReplaceAll(word, `\`, "/"))
}

// psData are the data commands of dataPositions that PowerShell also runs, by
// the name psName gives them; Write-Output and Write-Host read as echo.
var psData = map[string]string{
	"git": "git", "orca": "orca", "gh": "gh", "jitso": "jitso",
	"echo": "echo", "write-output": "echo", "write-host": "echo",
}

// powerShellDenial is the denial of a command of the PowerShell tool.
func (l Launcher) powerShellDenial(command string) Denial {
	return l.judgePowerShell(command, 0, false, map[judged]bool{})
}

// judgePowerShell is judge for a PowerShell line. quotedRuns is true for a line
// where a quoted first word is a program (the command line of cmd /c, a
// --command value); in PowerShell itself it is a string unless & or . runs it.
// A line that does not lex is judged by the old splitter, with the backslash
// as a path separator.
func (l Launcher) judgePowerShell(line string, depth int, quotedRuns bool, seen map[judged]bool) Denial {
	key := judged{line: line, powerShell: true, quotedRuns: quotedRuns}
	if seen[key] {
		return Denial{}
	}
	seen[key] = true
	cmds, ok := lexPowerShell(line)
	if !ok {
		return l.segmentDenial(strings.ReplaceAll(line, `\`, "/"))
	}
	for _, c := range cmds {
		words, called := c.words, c.called
		for len(words) > 1 && words[1] == (psWord{text: "="}) && strings.HasPrefix(words[0].text, "$") {
			words = words[2:]
		}
		if len(words) > 1 && words[0] == (psWord{text: "."}) {
			words, called = words[1:], true
		}
		if len(words) == 0 || words[0].quoted && !called && !quotedRuns {
			continue
		}
		texts := make([]string, len(words))
		for i, w := range words {
			texts[i] = w.text
		}
		read := slices.Clone(texts)
		if name, ok := psData[psName(read[0])]; ok {
			read[0] = name
		}
		data, isData := dataPositions(read)
		var text string
		if isData {
			text = matchText(read, data)
		} else {
			text = plainText(read)
		}
		if verb := l.LaunchVerb(text); verb != "" {
			return Denial{Verb: verb}
		}
		if depth >= maxInnerDepth {
			continue
		}
		if !isData && terminalMake.MatchString(text) {
			for _, script := range commandValues(texts) {
				if d := l.judgePowerShell(script, depth+1, true, seen); d.Verb != "" {
					return d
				}
			}
		}
		if d := l.psProgram(words, depth, seen); d.Verb != "" {
			return d
		}
	}
	return Denial{}
}

// psProgram judges the program of one PowerShell command: what Start-Process
// starts, the command line of cmd /c, powershell or pwsh -c and sh -c, and a
// harness in an invocation that can start a session.
func (l Launcher) psProgram(words []psWord, depth int, seen map[judged]bool) Denial {
	texts := make([]string, len(words))
	for i, w := range words {
		texts[i] = w.text
	}
	name, args := psName(texts[0]), texts[1:]
	if name == "start-process" || name == "saps" || name == "start" {
		target, targetArgs := startProcess(words[1:])
		if target == "" {
			return Denial{}
		}
		name, args = psName(target), targetArgs
	}
	switch {
	case windowsShells[name]:
		if cmd, ok := windowsCommand(name, args); ok {
			return l.judgePowerShell(strings.Join(cmd, " "), depth+1, name == "cmd", seen)
		}
	case shells[name]:
		if cmd, ok := shellCommand(args); ok {
			return l.judge(commandString(name, cmd), depth+1, false, seen)
		}
	case directHarnesses[name] && startsSession(name, args):
		return Denial{Verb: name}
	}
	return Denial{}
}

// startProcess is the program Start-Process starts and its arguments, given the
// words after it: -FilePath or the first positional word, then -ArgumentList or
// the second. A list is split at its commas and blanks. target is "" when the
// words name no program.
func startProcess(words []psWord) (target string, args []string) {
	i := 0
	// list reads the value at i, with the words a trailing comma joins to it.
	list := func() {
		for ; i < len(words); i++ {
			w := words[i].text
			for _, a := range strings.FieldsFunc(w, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
				args = append(args, strings.Trim(a, `"'`))
			}
			if !strings.HasSuffix(w, ",") && (i+1 >= len(words) || !strings.HasPrefix(words[i+1].text, ",")) {
				return
			}
		}
	}
	for ; i < len(words); i++ {
		w := words[i]
		if !w.quoted && len(w.text) > 1 && w.text[0] == '-' {
			param := strings.ToLower(w.text[1:])
			switch {
			case strings.HasPrefix("filepath", param):
				if i+1 < len(words) {
					i++
					target = words[i].text
				}
			case param == "args" || strings.HasPrefix("argumentlist", param):
				i++
				list()
			case startProcessValues(param):
				i++
			}
			continue
		}
		if target == "" {
			target = w.text
		} else {
			list()
		}
	}
	return target, args
}

// startProcessValues reports whether param, a Start-Process parameter or an
// abbreviation of one, takes a value that is neither the program nor its
// arguments.
func startProcessValues(param string) bool {
	return slices.ContainsFunc([]string{"workingdirectory", "verb", "credential", "windowstyle", "redirectstandardinput", "redirectstandardoutput", "redirectstandarderror", "environment"},
		func(full string) bool { return strings.HasPrefix(full, param) })
}

// windowsShells are the Windows programs that run a command line they are
// given.
var windowsShells = map[string]bool{"cmd": true, "powershell": true, "pwsh": true}

// windowsCommand is the words of the command line that the Windows shell name
// runs, given its arguments: what follows /c or /k for cmd (//c is how Git Bash
// spells it), and what follows -Command or an abbreviation of it (-c) for
// powershell and pwsh, unless -File comes first.
func windowsCommand(name string, words []string) (cmd []string, ok bool) {
	for i, w := range words {
		if name == "cmd" {
			switch strings.ToLower(w) {
			case "/c", "/k", "//c", "//k":
				return words[i+1:], true
			}
			continue
		}
		if len(w) < 2 || w[0] != '-' && w[0] != '/' {
			continue
		}
		param := strings.ToLower(strings.TrimLeft(w, "-/"))
		switch {
		case param == "":
		case strings.HasPrefix("command", param):
			return words[i+1:], true
		case strings.HasPrefix("file", param):
			return nil, false
		}
	}
	return nil, false
}
