package dispatchprefs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// RenderSummary builds the compact markdown file (~120 tokens) written to
// ~/.agents/DISPATCH-PREFERENCES.md and imported via @DISPATCH-PREFERENCES.md.
func RenderSummary(f File) string {
	var b strings.Builder
	b.WriteString("# Agent dispatch preferences\n\n")
	b.WriteString("Default harness and model per task tier (precedence: explicit user request > project `jitso/dispatch-preferences.yaml` > global `~/.jitso/dispatch-preferences.yaml`; never override an explicit user instruction):\n\n")
	for _, tier := range Tiers {
		e, ok := f.Tiers[tier]
		if !ok {
			continue
		}
		if e.Effort != "" {
			fmt.Fprintf(&b, "- %s: %s / %s (effort: %s)\n", tier, e.Harness, e.Model, e.Effort)
		} else {
			fmt.Fprintf(&b, "- %s: %s / %s\n", tier, e.Harness, e.Model)
		}
	}
	b.WriteString("\nUpdate with `jitso dispatch-prefs set <tier> --harness <h> --model <m> [--effort <e>]`, then `jitso dispatch-prefs sync`.\n")
	return b.String()
}

// lineEnding returns "\r\n" when content's first line break is CRLF, else "\n".
func lineEnding(content []byte) string {
	if i := bytes.IndexByte(content, '\n'); i > 0 && content[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// AddImport appends @DISPATCH-PREFERENCES.md at the end of content when it is
// not already present on its own line outside fenced code blocks. It preserves
// the file's line ending (\r\n or \n) and is idempotent.
func AddImport(content []byte) ([]byte, bool) {
	if hasImportLine(content) {
		return content, false
	}
	eol := lineEnding(content)
	if len(content) == 0 {
		return []byte(ImportLine + eol), true
	}
	var out bytes.Buffer
	out.Write(content)
	if !bytes.HasSuffix(content, []byte("\n")) {
		out.WriteString(eol)
	}
	// Separate with a blank line unless the file already ends with one.
	trimmedEnd := bytes.TrimSuffix(out.Bytes(), []byte(eol))
	if len(trimmedEnd) > 0 && !bytes.HasSuffix(trimmedEnd, []byte("\n")) {
		out.WriteString(eol)
	}
	out.WriteString(ImportLine)
	out.WriteString(eol)
	return out.Bytes(), true
}

// RemoveImport removes standalone @DISPATCH-PREFERENCES.md lines outside fenced
// code blocks and collapses the blank line added before a trailing import.
func RemoveImport(content []byte) ([]byte, bool) {
	if !hasImportLine(content) {
		return content, false
	}
	eol := lineEnding(content)
	hadTrailingNL := bytes.HasSuffix(content, []byte("\n"))
	rawLines := splitLines(string(content))

	var kept []string
	var removedAtEnd bool
	fenceChar := byte(0)
	fenceLen := 0
	for i, line := range rawLines {
		ch, n := fenceMarker(line)
		if fenceChar == 0 && ch != 0 {
			fenceChar, fenceLen = ch, n
		} else if fenceChar != 0 && ch == fenceChar && n >= fenceLen {
			fenceChar, fenceLen = 0, 0
		} else if fenceChar == 0 && strings.TrimSpace(line) == ImportLine {
			if i == len(rawLines)-1 {
				removedAtEnd = true
			}
			continue
		}
		kept = append(kept, line)
	}
	// Drop one trailing blank line that separated the removed trailing import.
	if removedAtEnd && len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	if len(kept) == 0 {
		return []byte{}, true
	}
	joined := strings.Join(kept, eol)
	if hadTrailingNL {
		joined += eol
	}
	return []byte(joined), true
}

func hasImportLine(content []byte) bool {
	fenceChar := byte(0)
	fenceLen := 0
	for _, line := range splitLines(string(content)) {
		ch, n := fenceMarker(line)
		if fenceChar == 0 && ch != 0 {
			fenceChar, fenceLen = ch, n
			continue
		}
		if fenceChar != 0 && ch == fenceChar && n >= fenceLen {
			fenceChar, fenceLen = 0, 0
			continue
		}
		if fenceChar == 0 && strings.TrimSpace(line) == ImportLine {
			return true
		}
	}
	return false
}

// splitLines splits text into lines without their \r\n or \n terminators.
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
	parts := strings.Split(s, "\n")
	for i, p := range parts {
		parts[i] = strings.TrimSuffix(p, "\r")
	}
	return parts
}

func fenceMarker(line string) (byte, int) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	return ch, n
}

// InstructionTarget is an existing global AGENTS.md or CLAUDE.md file to update
// with @DISPATCH-PREFERENCES.md.
type InstructionTarget struct {
	Path    string
	Display string
	Old     []byte
}

// GlobalInstructionTargets returns the existing global instruction files among
// ~/.agents/AGENTS.md, ~/.claude/CLAUDE.md and ~/.codex/AGENTS.md (or
// $CODEX_HOME/AGENTS.md when inside home), deduplicated by resolved real path.
func GlobalInstructionTargets(home, codexHome string) ([]InstructionTarget, []string, error) {
	codexDir := codexHome
	if codexDir == "" {
		codexDir = filepath.Join(home, ".codex")
	}
	type candidate struct {
		path    string
		display string
	}
	candidates := []candidate{
		{filepath.Join(home, ".agents", "AGENTS.md"), "~/.agents/AGENTS.md"},
		{filepath.Join(home, ".claude", "CLAUDE.md"), "~/.claude/CLAUDE.md"},
		{filepath.Join(codexDir, "AGENTS.md"), "~/.codex/AGENTS.md"},
	}
	if codexHome != "" {
		if rel, ok := relInside(home, filepath.Join(codexDir, "AGENTS.md")); ok {
			candidates[2].display = "~/" + filepath.ToSlash(rel)
		} else {
			candidates[2].display = filepath.Join(codexDir, "AGENTS.md")
		}
	}

	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		realHome = home
	}

	var targets []InstructionTarget
	var notes []string
	seen := map[string]string{}
	for _, c := range candidates {
		data, err := os.ReadFile(c.path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, nil, fmt.Errorf("could not read %s: %w", c.display, err)
		}
		realPath, err := filepath.EvalSymlinks(c.path)
		if err != nil {
			realPath = c.path
		}
		rel, ok := relInside(realHome, realPath)
		if !ok {
			notes = append(notes, fmt.Sprintf("note: skipped %s (resolves outside your home folder)", c.display))
			continue
		}
		if prev, dup := seen[realPath]; dup {
			notes = append(notes, fmt.Sprintf("note: %s is the same file as %s", c.display, prev))
			continue
		}
		seen[realPath] = c.display
		targets = append(targets, InstructionTarget{
			Path:    filepath.Join(home, rel),
			Display: c.display,
			Old:     data,
		})
	}
	return targets, notes, nil
}

func relInside(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}
