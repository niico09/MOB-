package process_test

import (
	"context"
	"strings"
	"testing"

	"mob/internal/process"
)

func TestExecRunnerReportsStderr(t *testing.T) {
	_, err := process.ExecRunner{}.Run(context.Background(), process.Command{
		Name: "sh", Args: []string{"-c", "echo oops >&2; exit 3"},
	})
	if err == nil || !strings.Contains(err.Error(), "oops") {
		t.Fatalf("err = %v", err)
	}
}

func TestExecRunnerPassesStdinAndDir(t *testing.T) {
	dir := t.TempDir()
	out, err := process.ExecRunner{}.Run(context.Background(), process.Command{
		Name: "sh", Args: []string{"-c", "cat; pwd"}, Dir: dir, Stdin: "in-",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "in-") || !strings.Contains(out, dir) {
		t.Fatalf("out = %q", out)
	}
}
