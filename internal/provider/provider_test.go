package provider_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"mob/internal/provider"
)

type fakeRunner struct {
	got    provider.Command
	out    string
	err    error
	called int
}

func (f *fakeRunner) Run(_ context.Context, c provider.Command) (string, error) {
	f.got = c
	f.called++
	return f.out, f.err
}

func TestBuildersProduceExpectedCommands(t *testing.T) {
	req := provider.Request{System: "SYS", Prompt: "hola", Model: "m1", Dir: "/proj"}
	cases := map[string]provider.Command{
		"claude":   {Name: "claude", Args: []string{"-p", "--append-system-prompt", "SYS", "--model", "m1"}, Dir: "/proj", Stdin: "hola"},
		"codex":    {Name: "codex", Args: []string{"exec", "--skip-git-repo-check", "-m", "m1", "SYS\n\n---\n\nhola"}, Dir: "/proj"},
		"opencode": {Name: "opencode", Args: []string{"run", "-m", "m1", "SYS\n\n---\n\nhola"}, Dir: "/proj"},
	}
	for name, want := range cases {
		r := &fakeRunner{out: "  answer \n"}
		p, err := provider.New(name, r)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := p.Ask(context.Background(), req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != "answer" {
			t.Errorf("%s: answer = %q, want trimmed %q", name, got, "answer")
		}
		if !reflect.DeepEqual(r.got, want) {
			t.Errorf("%s: command = %#v\nwant %#v", name, r.got, want)
		}
	}
}

func TestModelFlagOmittedWhenEmpty(t *testing.T) {
	r := &fakeRunner{}
	p, _ := provider.New("claude", r)
	if _, err := p.Ask(context.Background(), provider.Request{System: "S", Prompt: "P"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range r.got.Args {
		if a == "--model" {
			t.Fatalf("unexpected --model in %v", r.got.Args)
		}
	}
}

func TestEmptyPromptRejectedWithoutRunning(t *testing.T) {
	r := &fakeRunner{}
	p, _ := provider.New("codex", r)
	_, err := p.Ask(context.Background(), provider.Request{System: "S", Prompt: "  "})
	if !errors.Is(err, provider.ErrEmptyPrompt) || r.called != 0 {
		t.Fatalf("err = %v, called = %d", err, r.called)
	}
}

func TestRunnerErrorIsWrappedWithProviderName(t *testing.T) {
	r := &fakeRunner{err: errors.New("boom")}
	p, _ := provider.New("opencode", r)
	_, err := p.Ask(context.Background(), provider.Request{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "opencode") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnknownProvider(t *testing.T) {
	_, err := provider.New("gpt-web", &fakeRunner{})
	if !errors.Is(err, provider.ErrUnknownProvider) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "claude, codex, opencode") {
		t.Errorf("error should list known providers: %v", err)
	}
}

func TestExecRunnerReportsStderr(t *testing.T) {
	_, err := provider.ExecRunner{}.Run(context.Background(), provider.Command{
		Name: "sh", Args: []string{"-c", "echo oops >&2; exit 3"},
	})
	if err == nil || !strings.Contains(err.Error(), "oops") {
		t.Fatalf("err = %v", err)
	}
}

func TestExecRunnerPassesStdinAndDir(t *testing.T) {
	dir := t.TempDir()
	out, err := provider.ExecRunner{}.Run(context.Background(), provider.Command{
		Name: "sh", Args: []string{"-c", "cat; pwd"}, Dir: dir, Stdin: "in-",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "in-") || !strings.Contains(out, dir) {
		t.Fatalf("out = %q", out)
	}
}
