package fleet

import (
	"strings"
	"testing"

	"github.com/upex-galaxy/jitso/internal/registry"
)

func TestCloudAndSelfRows(t *testing.T) {
	launch := registry.Event{"v": float64(2), "event": "launch", "id": "L20261113T142233-a3f9", "name": "cloudy",
		"cloud": map[string]any{"url": "https://claude.ai/code/session_01X"}}
	rows := Rows(Options{}, registry.Fold([]registry.Event{launch}), nil, true)
	if len(rows) != 1 || rows[0].State != Cloud || !rows[0].IsCloud || rows[0].URL != "https://claude.ai/code/session_01X" {
		t.Fatalf("%+v", rows)
	}
	if text := Text(rows); !strings.Contains(text, "https://claude.ai/code/session_01X") || !strings.Contains(text, "1 cloud") {
		t.Errorf("text %q", text)
	}
	rows[0].Self = true
	if text := Text(rows); !strings.Contains(text, "L20261113T142233-a3f9 (you)") {
		t.Errorf("self %q", text)
	}
	out, err := JSON(rows, true)
	if err != nil || !strings.Contains(out, `"self": true`) || !strings.Contains(out, `"url": "https://claude.ai/code/session_01X"`) {
		t.Errorf("json %q %v", out, err)
	}
}
