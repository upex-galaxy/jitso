package usage

import (
	"math"
	"strings"
)

// Price is what one million tokens of a model cost, in US dollars.
type Price struct {
	Input        float64
	Output       float64
	CacheRead    float64
	CacheWrite5m float64
	CacheWrite1h float64
}

// WithDefaults fills the cache prices an owner left out from the input price,
// the way the API list prices relate: a cache read is 0.1x, a 5 minute cache
// write 1.25x and a 1 hour cache write 2x. A price that is set, even to 0,
// stays. The set arguments say which were given.
func (p Price) WithDefaults(readSet, write5mSet, write1hSet bool) Price {
	if !readSet {
		p.CacheRead = p.Input * 0.1
	}
	if !write5mSet {
		p.CacheWrite5m = p.Input * 1.25
	}
	if !write1hSet {
		p.CacheWrite1h = p.Input * 2
	}
	return p
}

// AsOf is the date of the built-in table below: the day its prices were read
// from the Anthropic pricing page. Update both together (docs/release.md).
const AsOf = "2026-12-02"

// builtin is the built-in table: model id prefix to price, at the API list
// prices of AsOf. The longest matching prefix wins. Not modelled: the higher
// Haiku 5.5 price above 100,000 prompt tokens (the lower one is used), batch,
// fast mode and regional pricing, so the estimate is a floor for such work.
var builtin = map[string]Price{
	"claude-fable-5-2":  {8, 40, 0.20, 10, 16},
	"claude-mythos-5-2": {8, 40, 0.20, 10, 16},
	"claude-fable-5-1":  {10, 50, 0.25, 12.5, 20},
	"claude-mythos-5-1": {10, 50, 0.25, 12.5, 20},
	"claude-fable-5":    {10, 50, 1, 12.5, 20},
	"claude-mythos-5":   {10, 50, 1, 12.5, 20},
	"claude-opus-5-5":   {4, 20, 0.20, 5, 8},
	"claude-opus-5":     {5, 25, 0.50, 6.25, 10},
	"claude-opus-4-8":   {5, 25, 0.50, 6.25, 10},
	"claude-opus-4-7":   {5, 25, 0.50, 6.25, 10},
	"claude-opus-4-6":   {5, 25, 0.50, 6.25, 10},
	"claude-opus-4-5":   {5, 25, 0.50, 6.25, 10},
	"claude-opus-4-1":   {15, 75, 1.50, 18.75, 30},
	"claude-opus-4":     {15, 75, 1.50, 18.75, 30},
	"claude-sonnet-5-5": {2, 10, 0.10, 2.5, 4},
	"claude-sonnet-5":   {2, 10, 0.20, 2.5, 4},
	"claude-sonnet-4":   {3, 15, 0.30, 3.75, 6},
	"claude-haiku-5-5":  {0.10, 0.50, 0.01, 0.125, 0.20},
	"claude-haiku-4-5":  {1, 5, 0.10, 1.25, 2},
}

// Prices are the prices a close uses: the owner's own first, then the
// built-in table. The zero value is the built-in table alone.
type Prices struct {
	// Owner is the prices block of ~/.jitso/jitso.yaml, model id prefix to
	// price.
	Owner map[string]Price
	// OwnerAsOf is the prices_as_of the owner wrote, "" for none.
	OwnerAsOf string
}

// AsOf is the date the prices are as of: the owner's when given, else the
// table's.
func (p Prices) AsOf() string {
	if p.OwnerAsOf != "" {
		return p.OwnerAsOf
	}
	return AsOf
}

// Lookup is the price of model: the owner's longest matching prefix, else the
// built-in longest matching prefix.
func (p Prices) Lookup(model string) (Price, bool) {
	if price, ok := longest(p.Owner, model); ok {
		return price, true
	}
	return longest(builtin, model)
}

func longest(table map[string]Price, model string) (Price, bool) {
	best, found := "", false
	for prefix := range table {
		if strings.HasPrefix(model, prefix) && (!found || len(prefix) > len(best)) {
			best, found = prefix, true
		}
	}
	return table[best], found
}

// Estimate is the cost of the totals at these prices.
type Estimate struct {
	// USD is the estimate; meaningful when Missing is empty.
	USD float64
	// Missing is the first model that has no price, in name order; for a
	// message that records no model it is NoModel.
	Missing string
	// AsOf is the date of the prices.
	AsOf       string
	unrecorded bool
}

// NoModel stands for a message whose transcript line records no model.
const NoModel = ""

// Known reports whether every model that used tokens has a price.
func (e Estimate) Known() bool { return e.Missing == "" && !e.unrecorded }

// Cost prices totals. A model that used no tokens needs no price.
func (p Prices) Cost(t Totals) Estimate {
	e := Estimate{AsOf: p.AsOf()}
	for _, model := range t.Models() {
		use := t.ByModel[model]
		if use.Empty() {
			continue
		}
		price, ok := p.Lookup(model)
		if !ok || model == NoModel {
			if model == NoModel {
				e.unrecorded = true
			} else if e.Missing == "" {
				e.Missing = model
			}
			continue
		}
		const m = 1_000_000.0
		e.USD += float64(use.Input)*price.Input/m + float64(use.Output)*price.Output/m +
			float64(use.CacheRead)*price.CacheRead/m +
			float64(use.CacheWrite5m)*price.CacheWrite5m/m + float64(use.CacheWrite1h)*price.CacheWrite1h/m
	}
	e.USD = math.Round(e.USD*1e6) / 1e6
	return e
}

// Unrecorded reports whether some tokens came from a message with no model.
func (e Estimate) Unrecorded() bool { return e.unrecorded }
