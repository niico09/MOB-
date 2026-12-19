package project

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"mob/internal/process"
)

// FlowBinary is the herdr-flow executable.
const FlowBinary = "herdr-flow"

// ErrBranchRequired is returned when parallel worktrees have no branch.
var ErrBranchRequired = errors.New("parallel worktrees need --branch")

// FlowRepo is one entry of the "repos" map in herdr-flow's flow.json.
// MOB only prints it: the user reviews and merges it into their config.
type FlowRepo struct {
	Workspace  string            `json:"workspace"`
	Path       string            `json:"path"`
	Layout     string            `json:"layout"`
	Worker     string            `json:"worker"`
	Gates      map[string]string `json:"gates"`
	BaseBranch string            `json:"base_branch"`
}

// FlowEntry maps a project to herdr-flow: the first worker role is the
// developer agent, every other role becomes a gate.
func FlowEntry(p Project) FlowRepo {
	gates := map[string]string{}
	var gateRoles []string
	if len(p.Workers) > 1 {
		gateRoles = p.Workers[1:]
	}
	for _, role := range gateRoles {
		gates[role] = p.FlowKey + "-" + role
	}
	return FlowRepo{
		Workspace:  filepath.Base(p.Repo),
		Path:       p.Repo,
		Layout:     "flow-" + p.FlowKey,
		Worker:     p.FlowKey + "-1",
		Gates:      gates,
		BaseBranch: p.BaseBranch,
	}
}

// ArmOptions configure how many flows to start.
type ArmOptions struct {
	Worktrees int    // 0 or 1: a single flow
	Branch    string // required when Worktrees > 1
	DryRun    bool
}

// ArmCommands returns one `herdr-flow arm` per worktree. Parallel worktrees
// get distinct branches (<branch>-<n>) because git checks out a branch in
// only one worktree at a time.
func ArmCommands(p Project, opts ArmOptions) ([]process.Command, error) {
	if opts.Worktrees < 0 {
		return nil, fmt.Errorf("worktrees must be >= 0, got %d", opts.Worktrees)
	}
	var keys []string
	switch {
	case opts.Worktrees <= 1 && opts.Branch == "":
		keys = []string{p.FlowKey}
	case opts.Worktrees <= 1:
		keys = []string{p.FlowKey + "@" + opts.Branch}
	case opts.Branch == "":
		return nil, ErrBranchRequired
	default:
		for i := 1; i <= opts.Worktrees; i++ {
			keys = append(keys, fmt.Sprintf("%s@%s-%d", p.FlowKey, opts.Branch, i))
		}
	}
	cmds := make([]process.Command, 0, len(keys))
	for _, k := range keys {
		args := []string{"arm", k, "--base", p.BaseBranch}
		if opts.DryRun {
			args = append(args, "--dry-run")
		}
		cmds = append(cmds, process.Command{Name: FlowBinary, Args: args, Dir: p.Repo})
	}
	return cmds, nil
}

// GitCLI implements Git with the git executable.
type GitCLI struct{ Runner process.Runner }

// IsRepo reports whether path is inside a git work tree.
func (g GitCLI) IsRepo(ctx context.Context, path string) bool {
	_, err := g.Runner.Run(ctx, process.Command{Name: "git", Args: []string{"-C", path, "rev-parse", "--git-dir"}})
	return err == nil
}

// Init creates a repository at path with the given initial branch.
func (g GitCLI) Init(ctx context.Context, path, branch string) error {
	_, err := g.Runner.Run(ctx, process.Command{Name: "git", Args: []string{"init", "-b", branch, path}})
	return err
}
