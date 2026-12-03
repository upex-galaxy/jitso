package cli

import (
	"github.com/upex-galaxy/jitso/internal/catalog"
	"github.com/upex-galaxy/jitso/internal/closeout"
	"github.com/upex-galaxy/jitso/internal/registry"
	"github.com/upex-galaxy/jitso/internal/usage"
)

// cost prices any Claude Code transcript with the estimator of close
// (internal/closeout): a path, a Claude session id or a launch id. It reads
// and writes nothing in the registry and never calls Orca.
func init() {
	Register(Command{
		Name:    "cost",
		Order:   25,
		Summary: "price a Claude Code transcript and its subagents: <transcript path|session id|launch id>",
		Run: func(ctx *Context, args []string) error {
			arg, err := closeout.ParseCostArgs(args)
			if err != nil {
				return err
			}
			out, err := closeout.Cost(arg, closeout.CostDeps{
				Home: ctx.Home(),
				Launches: func() ([]registry.Launch, error) {
					store, err := ctx.Registry()
					if err != nil {
						return nil, err
					}
					return registry.ReadLaunches(store)
				},
				LoadPrices: func() (usage.Prices, error) {
					return catalog.LoadPrices(ctx.Home())
				},
			})
			if err != nil {
				return err
			}
			ctx.Println(out)
			return nil
		},
	})
}
