// Package process abstracts running external programs so callers can be
// tested with a fake Runner.
package process

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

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
