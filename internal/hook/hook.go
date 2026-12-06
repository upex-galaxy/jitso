// Package hook is the decision logic and the I/O shell of the Claude Code
// hook that ships inside the jitso binary: `jitso hook guard` (the launch
// guard and the SessionEnd registry writer).
//
// It reads the hook JSON on stdin and answers on stdout as SPEC section 6.2
// says: nothing and exit 0 to stay out of the way, or one JSON object with a
// permissionDecision. The decisions are pure functions of the parsed input;
// stdin, stdout, the filesystem and the clock are injected by the caller.
package hook

import "github.com/upex-galaxy/jitso/internal/jsonx"

// The decisions a hook prints.
const (
	Allow = "allow"
	Deny  = "deny"
)

// Answer is the line a hook prints for decision (Allow or Deny) with reason:
// one JSON object and a newline, the shape Claude Code reads. For Allow with a
// non-empty reason, it also emits additionalContext so harnesses that surface
// advisory context on allowed PreToolUse calls show the warning to the agent.
func Answer(decision, reason string) []byte {
	fields := jsonx.Object{
		{Key: "hookEventName", Value: "PreToolUse"},
		{Key: "permissionDecision", Value: decision},
		{Key: "permissionDecisionReason", Value: reason},
	}
	if decision == Allow && reason != "" {
		fields = append(fields, jsonx.Field{Key: "additionalContext", Value: reason})
	}
	out, err := jsonx.Marshal(jsonx.Object{{Key: "hookSpecificOutput", Value: fields}})
	if err != nil {
		// Fail open: the guard advises and never blocks.
		return nil
	}
	return append(out, '\n')
}

// AntigravityAnswer is the line a hook prints for Antigravity's PreToolUse
// camelCase protocol: {"decision":"allow","reason":"..."} followed by a
// newline. Always exits 0; the guard advises and never blocks (D7).
func AntigravityAnswer(decision, reason string) []byte {
	fields := jsonx.Object{
		{Key: "decision", Value: decision},
	}
	if reason != "" {
		fields = append(fields, jsonx.Field{Key: "reason", Value: reason})
	}
	out, err := jsonx.Marshal(fields)
	if err != nil {
		return nil
	}
	return append(out, '\n')
}

// field is the value of a key of a decoded JSON object, nil when it is not an
// object or has no such key (JavaScript's `value?.key`).
func field(v any, key string) any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m[key]
}

// text is v when it is a string (JavaScript `typeof v === 'string'`).
func text(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}
