package catalog

import (
	"reflect"
	"testing"
)

func TestUnknownKeys(t *testing.T) {
	tests := []struct {
		yaml string
		want []string
	}{
		{"id: a\nmodel: m\n", nil},
		{"skills: [x]\n", []string{`unknown key "skills" (did you mean "skills_first"?)`}},
		{"servers: []\nskill: []\n", []string{`unknown key "servers" (did you mean "mcp"?)`, `unknown key "skill" (did you mean "skills_first"?)`}},
		{"modle: x\n", []string{`unknown key "modle" (did you mean "model"?)`}},
		{"colour: red\n", []string{`unknown key "colour"`}},
		{"budget: { tokenz: 1, usd: 2, tokens: 3 }\n", []string{`unknown key "budget.tokenz" (did you mean "tokens"?)`, `unknown key "budget.usd"`}},
	}
	for _, tt := range tests {
		t.Run(tt.yaml, func(t *testing.T) {
			raw, err := decodeYAML([]byte(tt.yaml))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, u := range unknownKeys(raw.(*Map)) {
				got = append(got, u.Problem())
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUnknownKeyWarning(t *testing.T) {
	got := UnknownKey{Key: "skills", Hint: "skills_first"}.Warning("jitso/builds/x.yaml")
	want := `jitso: warning: build jitso/builds/x.yaml has an unknown key "skills" (did you mean "skills_first"?); it is ignored`
	if got != want {
		t.Errorf("got %q", got)
	}
}

func TestEditDistance(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		n    int
	}{{"", "", 0}, {"model", "model", 0}, {"modle", "model", 2}, {"mcp", "mpc", 2}, {"abc", "", 3}} {
		if got := editDistance(tt.a, tt.b); got != tt.n {
			t.Errorf("%q %q = %d, want %d", tt.a, tt.b, got, tt.n)
		}
	}
}
