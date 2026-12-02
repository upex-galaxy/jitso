package doctor

import (
	"github.com/upex-galaxy/jitso/internal/catalog"
)

// checkPrices says which prices jitso close would use: the owner's from
// ~/.jitso/jitso.yaml when there are any, else the built-in table, named by
// its date. It never warns on the age of the table: the wall clock would turn
// every run into a warning once the date passed, with no change in the code
// (docs/decisions.md, Release 6 and its superseding row). The table is
// refreshed at each release (docs/release.md). It reports nothing when the
// prices block does not load: jitso close reports that.
func checkPrices(p Ports) []Line {
	prices, err := catalog.LoadPrices(p.Home)
	if err != nil {
		return nil
	}
	if len(prices.Owner) > 0 || prices.OwnerAsOf != "" {
		return []Line{{OK, "prices", "the USD estimate of jitso close uses the prices in ~/.jitso/jitso.yaml first (prices of " + prices.AsOf() + ")"}}
	}
	return []Line{{OK, "prices", "the USD estimate of jitso close uses prices of " + prices.AsOf() + " (refresh them at each release, or set prices in ~/.jitso/jitso.yaml)"}}
}
