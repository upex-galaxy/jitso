package settingsjson

import (
	"bytes"
	"strings"
	"testing"
)

func TestRegisterAntigravityCreateAndIdempotent(t *testing.T) {
	out, err := RegisterAntigravity(nil, Command)
	if err != nil {
		t.Fatalf("RegisterAntigravity(nil): %v", err)
	}
	if !strings.Contains(string(out), `"jitso-guard"`) || !strings.Contains(string(out), MatcherAntigravity) {
		t.Fatalf("unexpected fragment:\n%s", out)
	}
	st := AntigravityState(out)
	if !st.Registered() {
		t.Fatalf("AntigravityState.Registered() = false, want true (state=%+v)", st)
	}
	again, err := RegisterAntigravity(out, Command)
	if err != nil {
		t.Fatalf("second RegisterAntigravity: %v", err)
	}
	if !bytes.Equal(again, out) {
		t.Errorf("second RegisterAntigravity changed bytes")
	}
}

func TestRegisterAndUnregisterAntigravityPreservesSibling(t *testing.T) {
	existing := []byte("{\n  \"orca-status\": {\n    \"SessionStart\": [\n      {\n        \"type\": \"command\",\n        \"command\": \"orca hook\"\n      }\n    ]\n  }\n}\n")
	added, err := RegisterAntigravity(existing, Command)
	if err != nil {
		t.Fatalf("RegisterAntigravity: %v", err)
	}
	if !strings.Contains(string(added), `"orca-status"`) || !strings.Contains(string(added), `"jitso-guard"`) {
		t.Fatalf("missing sibling or jitso-guard:\n%s", added)
	}
	removed, err := UnregisterAntigravity(added)
	if err != nil {
		t.Fatalf("UnregisterAntigravity: %v", err)
	}
	if removed == nil {
		t.Fatalf("UnregisterAntigravity returned nil when sibling remained")
	}
	if strings.Contains(string(removed), `"jitso-guard"`) || !strings.Contains(string(removed), `"orca-status"`) {
		t.Fatalf("unexpected after unregister:\n%s", removed)
	}
}

func TestUnregisterAntigravityEmptyReturnsNil(t *testing.T) {
	doc, err := RegisterAntigravity(nil, Command)
	if err != nil {
		t.Fatalf("RegisterAntigravity: %v", err)
	}
	out, err := UnregisterAntigravity(doc)
	if err != nil {
		t.Fatalf("UnregisterAntigravity: %v", err)
	}
	if out != nil {
		t.Fatalf("UnregisterAntigravity = %q, want nil", out)
	}
}
