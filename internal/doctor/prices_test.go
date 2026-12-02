package doctor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/upex-galaxy/jitso/internal/usage"
)

func TestCheckPrices(t *testing.T) {
	way := func(home string, now time.Time) []Line {
		return checkPrices(Ports{Home: home, Now: func() time.Time { return now }}.withDefaults())
	}
	owner := func(t *testing.T, text string) string {
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".jitso"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".jitso", "jitso.yaml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return home
	}
	want := "the USD estimate of jitso close uses prices of " + usage.AsOf + " (refresh them at each release, or set prices in ~/.jitso/jitso.yaml)"
	t.Run("the built-in table is an ok line naming its date, at any age", func(t *testing.T) {
		for _, years := range []int{0, 1, 10} {
			got := way(t.TempDir(), time.Now().AddDate(years, 0, 0))
			if len(got) != 1 || got[0].Status != OK || got[0].Check != "prices" || got[0].Detail != want {
				t.Errorf("%d years: got %v", years, got)
			}
		}
	})
	t.Run("the owner's prices_as_of is named and never warns", func(t *testing.T) {
		home := owner(t, "version: 1\nprices_as_of: 2020-01-01\n")
		got := way(home, time.Now())
		if len(got) != 1 || got[0].Status != OK || got[0].Detail != "the USD estimate of jitso close uses the prices in ~/.jitso/jitso.yaml first (prices of 2020-01-01)" {
			t.Errorf("got %v", got)
		}
	})
	t.Run("an owner prices block says the override is used", func(t *testing.T) {
		home := owner(t, "version: 1\nprices:\n  claude-haiku: { input: 1, output: 1 }\n")
		got := way(home, time.Now())
		if len(got) != 1 || got[0].Status != OK || got[0].Detail != "the USD estimate of jitso close uses the prices in ~/.jitso/jitso.yaml first (prices of "+usage.AsOf+")" {
			t.Errorf("got %v", got)
		}
	})
	t.Run("an invalid prices block says nothing", func(t *testing.T) {
		if got := way(owner(t, "version: 1\nprices: [a]\n"), time.Now()); len(got) != 0 {
			t.Errorf("got %v", got)
		}
	})
}
