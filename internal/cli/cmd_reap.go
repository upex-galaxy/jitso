package cli

import (
	"github.com/upex-galaxy/jitso/internal/project"
	"github.com/upex-galaxy/jitso/internal/reap"
)

// reap ends the launches whose terminal is gone and lists the workers no
// launch explains (internal/reap); the list is output only. orca must be on
// PATH (exit 3) before the registry is read. `reap --worktrees` is the one
// mode that needs no Orca: it lists idle linked worktrees and writes nothing.
func init() {
	Register(Command{
		Name:    "reap",
		Order:   30,
		Summary: "mark finished launches against Orca and list workers that have no launch event (--worktrees: list idle linked worktrees)",
		Run: func(ctx *Context, args []string) error {
			list, err := reap.WantsWorktrees(args)
			if err != nil {
				return err
			}
			if list {
				return listWorktrees(ctx)
			}
			runs, err := reap.ParseArgs(args)
			if err != nil {
				return err
			}
			if err := ctx.OrcaInstalled(); err != nil {
				return err
			}
			root, err := ctx.HomeProject()
			if err != nil {
				return err
			}
			store, err := ctx.Registry()
			if err != nil {
				return err
			}
			out, err := reap.Run(runs, reap.Deps{
				StateDir: root.StateDir(),
				Store:    store,
				Orca:     ctx.Orca(),
				Now:      lifecycleNow(ctx),
				Err:      ctx.Warn,
			})
			if err != nil {
				return err
			}
			ctx.Println(out)
			return nil
		},
	})
}

func listWorktrees(ctx *Context) error {
	root, err := ctx.HomeProject()
	if err != nil {
		return err
	}
	store, err := ctx.Registry()
	if err != nil {
		return err
	}
	out, err := reap.Worktrees(reap.WorktreeDeps{Store: store, Git: reap.ExecGit, Primary: root.Primary, Real: project.Real})
	if err != nil {
		return err
	}
	ctx.Println(out)
	return nil
}
