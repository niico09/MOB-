package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"mob/internal/project"
)

// projectCommands are the `mob project` subcommands.
var projectCommands = map[string]func(ctx context.Context, a *App, args []string) error{
	"add":  runProjectAdd,
	"list": runProjectList,
	"flow": runProjectFlow,
	"arm":  runProjectArm,
}

func runProject(ctx context.Context, a *App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: project needs a subcommand (add, list, flow, arm)", errUsage)
	}
	sub, ok := projectCommands[args[0]]
	if !ok {
		return fmt.Errorf("%w: unknown project subcommand %q", errUsage, args[0])
	}
	return sub(ctx, a, args[1:])
}

func (a *App) projects(f *flagSet) (*project.Service, error) {
	return project.NewService(a.projectRoot(f), project.GitCLI{Runner: a.Runner})
}

func runProjectAdd(ctx context.Context, a *App, args []string) error {
	f := newFlags("project add")
	existing := f.String("existing", "", "")
	greenfield := f.String("greenfield", "", "")
	key := f.String("key", "", "")
	base := f.String("base", "", "")
	workers := f.String("workers", "", "")
	pos, err := f.parse(args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || (*existing == "") == (*greenfield == "") {
		return fmt.Errorf("%w: project add <trabajo/bot> (--existing <repo> | --greenfield <repo>)", errUsage)
	}
	kind, repo := project.Existing, *existing
	if *greenfield != "" {
		kind, repo = project.Greenfield, *greenfield
	}
	abs, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	svc, err := a.projects(f)
	if err != nil {
		return err
	}
	p, err := svc.Add(ctx, project.AddRequest{
		Bot: botPath(pos[0]), Kind: kind, Repo: abs, FlowKey: *key, BaseBranch: *base, Workers: splitList(*workers),
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "added %s project %s -> %s (flow key %s, workers %s)\n",
		p.Kind, p.Bot, p.Repo, p.FlowKey, strings.Join(p.Workers, ", "))
	fmt.Fprintf(a.Stdout, "next: mob project flow %s  # add the entry to ~/.config/herdr/flow.json\n", p.Bot)
	return nil
}

func runProjectList(_ context.Context, a *App, args []string) error {
	f := newFlags("project list")
	if _, err := f.parse(args); err != nil {
		return err
	}
	svc, err := a.projects(f)
	if err != nil {
		return err
	}
	ps, err := svc.List()
	if err != nil {
		return err
	}
	for _, p := range ps {
		fmt.Fprintf(a.Stdout, "%-30s %-10s %-15s %s\n", p.Bot, p.Kind, p.FlowKey, p.Repo)
	}
	return nil
}

func runProjectFlow(_ context.Context, a *App, args []string) error {
	f := newFlags("project flow")
	pos, err := f.parse(args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("%w: project flow <bot>", errUsage)
	}
	p, err := a.loadProject(f, pos[0])
	if err != nil {
		return err
	}
	enc := json.NewEncoder(a.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{"repos": map[string]project.FlowRepo{p.FlowKey: project.FlowEntry(p)}})
}

func runProjectArm(ctx context.Context, a *App, args []string) error {
	f := newFlags("project arm")
	worktrees := f.Int("worktrees", 1, "")
	branch := f.String("branch", "", "")
	dryRun := f.Bool("dry-run", false, "")
	pos, err := f.parse(args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("%w: project arm <bot> [--worktrees n] [--branch b] [--dry-run]", errUsage)
	}
	p, err := a.loadProject(f, pos[0])
	if err != nil {
		return err
	}
	out, err := a.armProject(ctx, p, project.ArmOptions{Worktrees: *worktrees, Branch: *branch, DryRun: *dryRun})
	fmt.Fprint(a.Stdout, out)
	return err
}

// armProject runs every herdr-flow arm command of p and returns the
// commands and their output, stopping at the first failure.
func (a *App) armProject(ctx context.Context, p project.Project, opts project.ArmOptions) (string, error) {
	cmds, err := project.ArmCommands(p, opts)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, c := range cmds {
		fmt.Fprintf(&b, "$ %s %s\n", c.Name, strings.Join(c.Args, " "))
		out, err := a.Runner.Run(ctx, c)
		b.WriteString(out)
		if err != nil {
			return b.String(), err
		}
	}
	return b.String(), nil
}

func (a *App) loadProject(f *flagSet, bot string) (project.Project, error) {
	svc, err := a.projects(f)
	if err != nil {
		return project.Project{}, err
	}
	return svc.Load(botPath(bot))
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
