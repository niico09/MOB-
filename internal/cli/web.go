package cli

import (
	"context"
	"fmt"
	"os/exec"

	"mob/internal/web"
)

func runWeb(ctx context.Context, a *App, args []string) error {
	f := newFlags("web")
	addr := f.String("addr", "127.0.0.1:7788", "")
	pos, err := f.parse(args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return fmt.Errorf("%w: web does not accept positional arguments", errUsage)
	}
	return web.Serve(ctx, web.Deps{
		Root: a.projectRoot(f), Getenv: a.Getenv, Runner: a.Runner, LookPath: exec.LookPath,
	}, *addr, a.Stdout)
}
