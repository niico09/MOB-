package cli

import (
	"context"
	"errors"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"mob/internal/bot"
	"mob/internal/bus"
	"mob/internal/project"
	"mob/internal/tui"
)

func runUI(ctx context.Context, a *App, args []string) error {
	f := newFlags("ui")
	if _, err := f.parse(args); err != nil {
		return err
	}
	model := tui.New(ctx, &uiBackend{app: a, flags: f})
	_, err := tea.NewProgram(model,
		tea.WithAltScreen(),
		tea.WithContext(ctx),
		tea.WithInput(a.Stdin),
		tea.WithOutput(a.Stdout),
	).Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil // interrupted by the user
	}
	return err
}

// uiBackend adapts the CLI services to tui.Backend.
type uiBackend struct {
	app   *App
	flags *flagSet
}

func (b *uiBackend) Bots() ([]string, error) {
	tree, err := bot.Scan(os.DirFS(b.app.projectRoot(b.flags)))
	if err != nil {
		return nil, err
	}
	nodes := tree.Nodes()
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.Path)
	}
	return out, nil
}

func (b *uiBackend) Details(path string) (tui.Details, error) {
	r, err := b.app.resolver(b.flags)
	if err != nil {
		return tui.Details{}, err
	}
	res, err := r.Resolve(path, bot.Options{})
	if err != nil {
		return tui.Details{}, err
	}
	d := tui.Details{Resolution: res}
	p, err := b.app.loadProject(b.flags, path)
	switch {
	case err == nil:
		d.Project = &p
	case !errors.Is(err, project.ErrNotProject):
		return tui.Details{}, err
	}
	return d, nil
}

func (b *uiBackend) NewChat(path string) (tui.Chat, error) {
	return b.app.newSession(b.flags, path, "", "", false)
}

func (b *uiBackend) Log(path string) ([]bus.Envelope, error) {
	return bus.NewJSONLLog(b.app.logPath(b.flags)).Read(bus.Filter{Bot: path})
}

func (b *uiBackend) Arm(ctx context.Context, path string, dryRun bool) (string, error) {
	p, err := b.app.loadProject(b.flags, path)
	if err != nil {
		return "", err
	}
	return b.app.armProject(ctx, p, project.ArmOptions{DryRun: dryRun})
}
