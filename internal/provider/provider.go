// Package provider runs LLM requests through the official CLIs
// (claude, codex, opencode). Each CLI keeps its own authentication;
// MOB never reads or stores credentials.
package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// Default is the provider used when no configuration selects one.
const Default = "claude"

var (
	// ErrUnknownProvider is returned for a provider name without a builder.
	ErrUnknownProvider = errors.New("unknown provider")
	// ErrEmptyPrompt is returned when a request has no prompt text.
	ErrEmptyPrompt = errors.New("empty prompt")
)

// Request is one prompt sent to a provider.
type Request struct {
	System string // bot instructions and context
	Prompt string // user turn, possibly with transcript
	Model  string // optional model override
	Dir    string // working directory for the CLI (project root)
}

// Provider answers a single request.
type Provider interface {
	Ask(ctx context.Context, req Request) (string, error)
}

// Command is a process invocation.
type Command struct {
	Name  string
	Args  []string
	Dir   string
	Stdin string
}

// Runner executes a Command and returns its stdout.
type Runner interface {
	Run(ctx context.Context, c Command) (string, error)
}

// builder turns a request into the command line of one CLI.
type builder func(Request) Command

// builders is the registry of supported CLIs. Adding a provider means
// adding one entry here; nothing else changes.
var builders = map[string]builder{
	"claude": func(r Request) Command {
		// The user prompt goes through stdin so it can never be parsed as a flag.
		args := []string{"-p", "--append-system-prompt", r.System}
		args = appendModel(args, "--model", r.Model)
		return Command{Name: "claude", Args: args, Dir: r.Dir, Stdin: r.Prompt}
	},
	"codex": func(r Request) Command {
		args := appendModel([]string{"exec", "--skip-git-repo-check"}, "-m", r.Model)
		return Command{Name: "codex", Args: append(args, combine(r)), Dir: r.Dir}
	},
	"opencode": func(r Request) Command {
		args := appendModel([]string{"run"}, "-m", r.Model)
		return Command{Name: "opencode", Args: append(args, combine(r)), Dir: r.Dir}
	},
}

// Names lists the supported providers, sorted.
func Names() []string {
	out := make([]string, 0, len(builders))
	for n := range builders {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// New returns the provider called name, executing through runner.
func New(name string, runner Runner) (Provider, error) {
	b, ok := builders[name]
	if !ok {
		return nil, fmt.Errorf("%w %q (known: %s)", ErrUnknownProvider, name, strings.Join(Names(), ", "))
	}
	if runner == nil {
		return nil, fmt.Errorf("provider %s: runner is nil", name)
	}
	return &cliProvider{name: name, build: b, runner: runner}, nil
}

type cliProvider struct {
	name   string
	build  builder
	runner Runner
}

func (p *cliProvider) Ask(ctx context.Context, req Request) (string, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return "", ErrEmptyPrompt
	}
	out, err := p.runner.Run(ctx, p.build(req))
	if err != nil {
		return "", fmt.Errorf("provider %s: %w", p.name, err)
	}
	return strings.TrimSpace(out), nil
}

func appendModel(args []string, flag, model string) []string {
	if model == "" {
		return args
	}
	return append(args, flag, model)
}

// combine merges system and prompt for CLIs without a system-prompt flag.
// The system text comes first, so the argument never starts with "-".
func combine(r Request) string {
	if r.System == "" {
		return r.Prompt
	}
	return r.System + "\n\n---\n\n" + r.Prompt
}

// ExecRunner runs commands as real processes.
type ExecRunner struct{}

// Run executes c and returns stdout; stderr is included in errors.
func (ExecRunner) Run(ctx context.Context, c Command) (string, error) {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir = c.Dir
	if c.Stdin != "" {
		cmd.Stdin = strings.NewReader(c.Stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return "", fmt.Errorf("run %s: %w", c.Name, err)
		}
		return "", fmt.Errorf("run %s: %w: %s", c.Name, err, msg)
	}
	return stdout.String(), nil
}
