package catalog

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/upex-galaxy/jitso/internal/jsconv"
	"github.com/upex-galaxy/jitso/internal/usage"
)

var priceDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// priceKeys are the keys of one entry of the prices block, in the order
// problems name them.
var priceKeys = []string{"input", "output", "cache_read", "cache_write_5m", "cache_write_1h"}

// LoadPrices reads the prices block and prices_as_of of ~/.jitso/jitso.yaml
// under home: the owner's prices for jitso close, which beat the built-in
// table. Nothing else of the file is read, so a problem elsewhere in it never
// stops a close. A missing file, no home or no block is no owner prices. An
// invalid block is an Env failure (exit 3) that names the problem.
func LoadPrices(home string) (usage.Prices, error) {
	if home == "" {
		return usage.Prices{}, nil
	}
	data, err := os.ReadFile(filepath.Join(home, ".jitso", "jitso.yaml"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return usage.Prices{}, nil
		}
		return usage.Prices{}, userInvalid(err.Error())
	}
	raw, err := decodeYAML(data)
	if err != nil {
		// The same file fails every user-layer command with the decoder's
		// message; a close has nothing to price with, so it uses the built-in
		// table and leaves the report to those commands.
		return usage.Prices{}, nil
	}
	m, ok := raw.(*Map)
	if !ok {
		return usage.Prices{}, nil
	}
	return pricesFrom(m)
}

func pricesFrom(m *Map) (usage.Prices, error) {
	var out usage.Prices
	if v, present := m.Get("prices_as_of"); present && v != nil {
		date := jsconv.String(v)
		if !priceDate.MatchString(date) {
			return usage.Prices{}, userInvalid("prices_as_of must be a date written YYYY-MM-DD")
		}
		out.OwnerAsOf = date
	}
	v, present := m.Get("prices")
	if !present || v == nil {
		return out, nil
	}
	block, ok := v.(*Map)
	if !ok {
		return usage.Prices{}, userInvalid("prices must be a mapping of model id prefix to a price mapping")
	}
	out.Owner = map[string]usage.Price{}
	for _, model := range block.Keys() {
		entry, ok := block.Value(model).(*Map)
		if !ok {
			return usage.Prices{}, userInvalid("prices." + model + " must be a mapping with input and output")
		}
		for _, key := range entry.Keys() {
			known := false
			for _, k := range priceKeys {
				known = known || k == key
			}
			if !known {
				return usage.Prices{}, userInvalid("prices." + model + " has an unknown key " + key + " (use " + strings.Join(priceKeys, ", ") + ")")
			}
		}
		var nums [5]float64
		var set [5]bool
		for i, key := range priceKeys {
			v, present := entry.Get(key)
			if !present {
				continue
			}
			n, ok := number(v)
			if !ok || n < 0 {
				return usage.Prices{}, userInvalid("prices." + model + "." + key + " must be a number of at least 0")
			}
			nums[i], set[i] = n, true
		}
		if !set[0] || !set[1] {
			return usage.Prices{}, userInvalid("prices." + model + " must give input and output")
		}
		price := usage.Price{Input: nums[0], Output: nums[1], CacheRead: nums[2], CacheWrite5m: nums[3], CacheWrite1h: nums[4]}
		out.Owner[model] = price.WithDefaults(set[2], set[3], set[4])
	}
	return out, nil
}

// number is v as a number when the YAML held one.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}
