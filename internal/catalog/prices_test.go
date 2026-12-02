package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePrices(t *testing.T, text string) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".jitso"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".jitso", "jitso.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestLoadPrices(t *testing.T) {
	t.Run("no file, no home, no block are no owner prices", func(t *testing.T) {
		for _, home := range []string{"", t.TempDir(), writePrices(t, "version: 1\n")} {
			p, err := LoadPrices(home)
			if err != nil || len(p.Owner) != 0 || p.OwnerAsOf != "" {
				t.Errorf("home %q: %+v %v", home, p, err)
			}
		}
	})
	t.Run("a block fills the cache prices from the input price", func(t *testing.T) {
		p, err := LoadPrices(writePrices(t, "prices_as_of: 2026-01-02\nprices:\n  claude-haiku: { input: 2, output: 4 }\n  claude-opus: { input: 1, output: 1, cache_read: 0 }\n"))
		if err != nil || p.OwnerAsOf != "2026-01-02" {
			t.Fatalf("%+v %v", p, err)
		}
		h := p.Owner["claude-haiku"]
		if h.CacheRead != 0.2 || h.CacheWrite5m != 2.5 || h.CacheWrite1h != 4 {
			t.Errorf("defaults: %+v", h)
		}
		if p.Owner["claude-opus"].CacheRead != 0 {
			t.Errorf("a price set to 0 stays 0: %+v", p.Owner["claude-opus"])
		}
	})
	t.Run("a block that is not valid is an environment failure", func(t *testing.T) {
		for text, want := range map[string]string{
			"prices: [a]\n":                            "prices must be a mapping",
			"prices:\n  m: { input: 1 }\n":             "must give input and output",
			"prices:\n  m: { input: -1, output: 1 }\n": "at least 0",
			"prices_as_of: soon\n":                     "YYYY-MM-DD",
		} {
			_, err := LoadPrices(writePrices(t, text))
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%q: %v, want %q", text, err, want)
			}
		}
	})
}
