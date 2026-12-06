package settingsjson

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/upex-galaxy/jitso/internal/jsonx"
)

// AntigravityHookName is the top-level named hook key JITSO owns in
// Antigravity's .agents/hooks.json and ~/.gemini/config/hooks.json.
const AntigravityHookName = "jitso-guard"

// MatcherAntigravity matches Antigravity's shell tool (run_command) and any
// orca MCP server tool.
const MatcherAntigravity = "run_command|mcp__.*orca.*__.*"

// antigravityHookObj builds the canonical "jitso-guard" value for command.
func antigravityHookObj(command string) jsonx.Object {
	return jsonx.Object{
		{Key: EventPreToolUse, Value: []any{group(MatcherAntigravity, command)}},
	}
}

// AntigravityFragment is the standalone hooks.json document for Antigravity
// (used for new files, launch-dir guards, and manual instructions).
func AntigravityFragment(command string) []byte {
	doc := jsonx.Object{{Key: AntigravityHookName, Value: antigravityHookObj(command)}}
	out, err := jsonx.MarshalIndent(doc, DefaultIndent)
	if err != nil {
		panic("settingsjson: " + err.Error())
	}
	return append(out, '\n')
}

// parseAntigravity decodes doc as an ordered top-level JSON object without
// assuming a Claude/Codex "hooks" wrapper.
func parseAntigravity(doc []byte) (jsonx.Object, string, *Problem) {
	crlf := "\n"
	if bytes.Contains(doc, []byte("\r\n")) {
		if bytes.Contains(bytes.ReplaceAll(doc, []byte("\r\n"), nil), []byte("\n")) {
			return nil, "", &Problem{Kind: KindLineEnds}
		}
		crlf = "\r\n"
	}
	dec := json.NewDecoder(bytes.NewReader(doc))
	v, err := decodeOrdered(dec)
	if err != nil {
		return nil, "", &Problem{Kind: KindSyntax, Detail: err.Error()}
	}
	if dec.More() {
		return nil, "", &Problem{Kind: KindSyntax, Detail: "unexpected trailing data"}
	}
	obj, ok := v.(jsonx.Object)
	if !ok {
		return nil, "", &Problem{Kind: KindNotObject}
	}
	return obj, crlf, nil
}

func decodeOrdered(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch delim {
	case '{':
		obj := jsonx.Object{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := k.(string)
			val, err := decodeOrdered(dec)
			if err != nil {
				return nil, err
			}
			obj = append(obj, jsonx.Field{Key: key, Value: val})
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return obj, nil
	case '[':
		list := []any{}
		for dec.More() {
			val, err := decodeOrdered(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, val)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return list, nil
	}
	return tok, nil
}

// RegisterAntigravity returns Antigravity's hooks.json with the "jitso-guard"
// named hook set to command, preserving all other top-level named hooks in
// order. A nil doc creates a new file.
func RegisterAntigravity(doc []byte, command string) ([]byte, error) {
	if doc == nil {
		return AntigravityFragment(command), nil
	}
	root, eol, p := parseAntigravity(doc)
	if p != nil {
		return nil, p
	}
	want := antigravityHookObj(command)
	if existing, ok := lookup(root, AntigravityHookName); ok {
		a, _ := jsonx.Marshal(existing)
		b, _ := jsonx.Marshal(want)
		if bytes.Equal(a, b) {
			return doc, nil
		}
	}
	root = with(root, AntigravityHookName, want)
	out, err := jsonx.MarshalIndent(root, DefaultIndent)
	if err != nil {
		return nil, err
	}
	out = append(out, '\n')
	if eol == "\r\n" {
		out = bytes.ReplaceAll(out, []byte("\n"), []byte("\r\n"))
	}
	return out, nil
}

// UnregisterAntigravity removes "jitso-guard" from Antigravity's hooks.json.
// When no other named hooks remain, it returns nil, nil so the file is deleted.
func UnregisterAntigravity(doc []byte) ([]byte, error) {
	if doc == nil {
		return nil, nil
	}
	root, eol, p := parseAntigravity(doc)
	if p != nil {
		return nil, p
	}
	if _, ok := lookup(root, AntigravityHookName); !ok {
		return doc, nil
	}
	kept := make(jsonx.Object, 0, len(root))
	for _, f := range root {
		if f.Key != AntigravityHookName {
			kept = append(kept, f)
		}
	}
	if len(kept) == 0 {
		return nil, nil
	}
	out, err := jsonx.MarshalIndent(kept, DefaultIndent)
	if err != nil {
		return nil, err
	}
	out = append(out, '\n')
	if eol == "\r\n" {
		out = bytes.ReplaceAll(out, []byte("\n"), []byte("\r\n"))
	}
	return out, nil
}

// AntigravityState reads an Antigravity hooks.json and reports whether
// jitso-guard is registered on PreToolUse for run_command and orca MCP.
// Antigravity has no SessionEnd event (its Stop event fires every turn), so
// SessionEnd is set true when PreToolUse is covered, allowing Registered() to
// report full registration uniformly.
func AntigravityState(doc []byte) HookState {
	var s HookState
	if doc == nil {
		return s
	}
	root, _, p := parseAntigravity(doc)
	if p != nil {
		s.Err = p
		return s
	}
	seen := map[string]bool{}
	for _, entry := range root {
		hookObj, ok := entry.Value.(jsonx.Object)
		if !ok {
			continue
		}
		if en, ok := lookup(hookObj, "enabled"); ok && en == false {
			continue
		}
		pre, ok := lookup(hookObj, EventPreToolUse)
		if !ok {
			continue
		}
		for _, g := range asList(pre) {
			grp, ok := g.(jsonx.Object)
			if !ok {
				continue
			}
			for _, h := range handlers(grp) {
				if !isHandler(h, "") {
					continue
				}
				c, _ := lookup(h.(jsonx.Object), "command")
				if cmd, ok := c.(string); ok && !seen[cmd] {
					seen[cmd] = true
					s.Commands = append(s.Commands, cmd)
				}
			}
			if !isGroup(grp, "") {
				continue
			}
			m, _ := lookup(grp, "matcher")
			matcher, _ := m.(string)
			if matcher == MatcherAntigravity {
				s.Bash, s.MCP, s.SessionEnd = true, true, true
			} else {
				if strings.Contains(matcher, "run_command") {
					s.Bash = true
				}
				if strings.Contains(matcher, "orca") {
					s.MCP = true
				}
				if s.Bash && s.MCP {
					s.SessionEnd = true
				}
			}
		}
	}
	return s
}
