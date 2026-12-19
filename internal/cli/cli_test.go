package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mob/internal/bot"
	"mob/internal/cli"
	"mob/internal/provider"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, c := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type fakeRunner struct {
	cmds    []provider.Command
	answers []string
	err     error
}

func (f *fakeRunner) Run(_ context.Context, c provider.Command) (string, error) {
	f.cmds = append(f.cmds, c)
	if f.err != nil {
		return "", f.err
	}
	if len(f.answers) == 0 {
		return "ok", nil
	}
	a := f.answers[0]
	f.answers = f.answers[1:]
	return a, nil
}

type harness struct {
	env    map[string]string
	stdin  string
	runner *fakeRunner
}

func (h harness) run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	if h.runner == nil {
		h.runner = &fakeRunner{}
	}
	app := &cli.App{
		Stdin:  strings.NewReader(h.stdin),
		Stdout: &out,
		Stderr: &errb,
		Getenv: func(k string) string { return h.env[k] },
		Runner: h.runner,
	}
	code := app.Run(context.Background(), args)
	return code, out.String(), errb.String()
}

func run(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	return harness{env: env}.run(args...)
}

func TestTreeListsBots(t *testing.T) {
	root := writeTree(t, map[string]string{
		"personales/familia/index.md": "x",
		"trabajo/DUCE/BE/index.md":    "y",
	})
	code, out, errOut := run(t, map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}, "tree", "--root", root)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"personales/familia", "trabajo/DUCE/BE"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestResolveJSONWithFlagsAfterBot(t *testing.T) {
	root := writeTree(t, map[string]string{
		"personales/familia/index.md":       "members: 4",
		"personales/familia/skills/plan.md": "plan",
	})
	global := writeTree(t, map[string]string{"skills/commit.md": "c", "index.md": "g"})
	code, out, errOut := run(t, map[string]string{"MOB_ROOT": root, "MOB_GLOBAL_DIR": global},
		"resolve", "personales/familia", "--json", "--no-global")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var res bot.Resolution
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if res.InheritGlobal || len(res.Skills) != 1 || res.Skills[0].Name != "plan" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
}

func TestResolveTextShowsSections(t *testing.T) {
	root := writeTree(t, map[string]string{"trabajo/DUCE/index.md": "duce ctx"})
	code, out, _ := run(t, map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}, "resolve", "--root", root, "trabajo/DUCE")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"Bot: trabajo/DUCE", "Context", "duce ctx", "Skills", "MCP"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestResolveUnknownBotFails(t *testing.T) {
	root := writeTree(t, map[string]string{"trabajo/DUCE/index.md": "x"})
	code, _, errOut := run(t, nil, "resolve", "--root", root, "trabajo/NOPE")
	if code != 1 || !strings.Contains(errOut, "bot not found: trabajo/NOPE") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{{}, {"bogus"}, {"resolve"}} {
		code, _, errOut := run(t, nil, args...)
		if code != 2 || !strings.Contains(errOut, "usage: mob") {
			t.Errorf("args %v: code=%d stderr=%q", args, code, errOut)
		}
	}
}

func TestWebCommandAppearsInUsage(t *testing.T) {
	code, _, errOut := run(t, nil)
	if code != 2 || !strings.Contains(errOut, "web [--root dir] [--addr host:port]") || !strings.Contains(errOut, "serve the local web UI") {
		t.Fatalf("web command missing from usage: code=%d stderr=%q", code, errOut)
	}
	code, _, errOut = run(t, nil, "web", "unexpected")
	if code != 2 || !strings.Contains(errOut, "usage: mob") {
		t.Fatalf("web positional argument: code=%d stderr=%q", code, errOut)
	}
}

func chatTree(t *testing.T) string {
	return writeTree(t, map[string]string{
		"mob.toml":                    "provider = \"codex\"\n",
		"trabajo/DUCE/index.md":       "duce ctx",
		"trabajo/DUCE/BE/mob.toml":    "provider = \"opencode\"\nmodel = \"be-model\"\n",
		"personales/familia/index.md": "members: 4",
	})
}

func TestChatOneShotUsesBotProviderAndContext(t *testing.T) {
	root := chatTree(t)
	r := &fakeRunner{answers: []string{"hola!"}}
	code, out, errOut := harness{env: map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}, runner: r}.
		run("chat", "--root", root, "trabajo/DUCE", "qué", "tal")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if strings.TrimSpace(out) != "hola!" {
		t.Errorf("stdout = %q", out)
	}
	c := r.cmds[0]
	prompt := c.Args[len(c.Args)-1]
	if c.Name != "codex" || !strings.Contains(prompt, "duce ctx") || !strings.HasSuffix(prompt, "qué tal") {
		t.Errorf("command = %#v", c)
	}
	if !filepath.IsAbs(c.Dir) {
		t.Errorf("dir %q must be absolute", c.Dir)
	}
}

func TestChatProviderAndModelPrecedence(t *testing.T) {
	root := chatTree(t)
	env := map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}

	r := &fakeRunner{}
	harness{env: env, runner: r}.run("chat", "--root", root, "trabajo/DUCE/BE", "hi")
	if c := r.cmds[0]; c.Name != "opencode" || !containsSeq(c.Args, "-m", "be-model") {
		t.Errorf("bot config: %#v", c)
	}

	r = &fakeRunner{}
	harness{env: env, runner: r}.run("chat", "--root", root, "trabajo/DUCE/BE", "hi", "--provider", "claude", "--model", "flag-model")
	if c := r.cmds[0]; c.Name != "claude" || !containsSeq(c.Args, "--model", "flag-model") || c.Stdin != "hi" {
		t.Errorf("flags: %#v", c)
	}

	r = &fakeRunner{}
	noProvider := writeTree(t, map[string]string{"personales/a/index.md": "a"})
	harness{env: env, runner: r}.run("chat", "--root", noProvider, "personales/a", "hi")
	if r.cmds[0].Name != provider.Default {
		t.Errorf("default provider = %q", r.cmds[0].Name)
	}
}

func TestChatREPLKeepsHistoryAndSurvivesErrors(t *testing.T) {
	root := chatTree(t)
	r := &fakeRunner{answers: []string{"A1", "A2"}}
	code, out, errOut := harness{
		env:    map[string]string{"MOB_GLOBAL_DIR": t.TempDir()},
		stdin:  "first\n\nsecond\n/exit\nnever\n",
		runner: r,
	}.run("chat", "--root", root, "personales/familia", "--provider", "claude")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if len(r.cmds) != 2 {
		t.Fatalf("calls = %d, want 2 (empty line skipped, /exit stops)", len(r.cmds))
	}
	if !strings.Contains(r.cmds[1].Stdin, "User: first\nAssistant: A1") {
		t.Errorf("history missing: %q", r.cmds[1].Stdin)
	}
	if out != "A1\nA2\n" {
		t.Errorf("stdout = %q", out)
	}
}

func TestChatREPLReportsProviderErrorAndContinues(t *testing.T) {
	root := chatTree(t)
	r := &fakeRunner{err: errors.New("not logged in")}
	code, _, errOut := harness{
		env: map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}, stdin: "a\nb\n", runner: r,
	}.run("chat", "--root", root, "personales/familia")
	if code != 0 || len(r.cmds) != 2 || strings.Count(errOut, "not logged in") != 2 {
		t.Fatalf("code=%d calls=%d stderr=%q", code, len(r.cmds), errOut)
	}
}

func TestChatErrors(t *testing.T) {
	root := chatTree(t)
	env := map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}
	code, _, errOut := harness{env: env}.run("chat", "--root", root, "trabajo/DUCE", "hi", "--provider", "gpt-web")
	if code != 1 || !strings.Contains(errOut, "unknown provider") {
		t.Errorf("unknown provider: code=%d stderr=%q", code, errOut)
	}
	code, _, errOut = harness{env: env}.run("chat")
	if code != 2 || !strings.Contains(errOut, "usage: mob") {
		t.Errorf("missing bot: code=%d stderr=%q", code, errOut)
	}
}

func containsSeq(args []string, a, b string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == a && args[i+1] == b {
			return true
		}
	}
	return false
}

func busTree(t *testing.T) string {
	return writeTree(t, map[string]string{
		"personales/familia/index.md": "fam",
		"trabajo/DUCE/BE/index.md":    "be ctx",
		"trabajo/DUCE/FE/index.md":    "fe ctx",
	})
}

func TestSendDeliversThroughReceiverAndLogs(t *testing.T) {
	root := busTree(t)
	env := map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}
	r := &fakeRunner{answers: []string{"deploy at 5"}}
	code, out, errOut := harness{env: env, runner: r}.
		run("send", "--root", root, "trabajo/DUCE/BE", "trabajo/DUCE/FE", "when", "deploy?", "--trace", "t-9")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if strings.TrimSpace(out) != "deploy at 5" || !strings.Contains(errOut, "trace: t-9") {
		t.Fatalf("stdout=%q stderr=%q", out, errOut)
	}
	c := r.cmds[0]
	if !strings.Contains(c.Args[2], "fe ctx") || !strings.Contains(c.Stdin, `Message from bot "trabajo/DUCE/BE"`) || !strings.Contains(c.Stdin, "when deploy?") {
		t.Errorf("receiver not used: %#v", c)
	}

	code, out, _ = harness{env: env}.run("log", "--root", root, "--trace", "t-9")
	if code != 0 || strings.Count(out, "\n") != 2 || !strings.Contains(out, "delivered") || !strings.Contains(out, "reply") {
		t.Fatalf("log: code=%d out=%q", code, out)
	}
	code, out, _ = harness{env: env}.run("log", "--root", root, "--json", "--bot", "personales/familia")
	if code != 0 || out != "" {
		t.Fatalf("log filter: code=%d out=%q", code, out)
	}
}

func TestSendCrossFamilyDenied(t *testing.T) {
	root := busTree(t)
	env := map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}
	r := &fakeRunner{}
	code, _, errOut := harness{env: env, runner: r}.run("send", "--root", root, "personales/familia", "trabajo/DUCE/BE", "hi")
	if code != 1 || !strings.Contains(errOut, "message denied") || len(r.cmds) != 0 {
		t.Fatalf("code=%d stderr=%q calls=%d", code, errOut, len(r.cmds))
	}
	_, out, _ := harness{env: env}.run("log", "--root", root, "--json")
	if !strings.Contains(out, `"status":"denied"`) {
		t.Fatalf("denied not logged: %q", out)
	}
}

func TestSendUsage(t *testing.T) {
	code, _, errOut := run(t, nil, "send", "a", "b")
	if code != 2 || !strings.Contains(errOut, "usage: mob") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestProjectAddFlowAndArm(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(t.TempDir(), "new-api")
	r := &fakeRunner{}
	h := harness{env: map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}, runner: r}

	code, out, errOut := h.run("project", "add", "--root", root, "trabajo/CLANK/API", "--greenfield", repo, "--workers", "dev, qa")
	if code != 0 {
		t.Fatalf("add: exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "added greenfield project trabajo/CLANK/API") || r.cmds[0].Name != "git" {
		t.Fatalf("add: out=%q cmds=%#v", out, r.cmds)
	}

	code, out, _ = h.run("project", "list", "--root", root)
	if code != 0 || !strings.Contains(out, "trabajo/CLANK/API") || !strings.Contains(out, "new-api") {
		t.Fatalf("list: %q", out)
	}

	code, out, _ = h.run("project", "flow", "--root", root, "trabajo/CLANK/API")
	var flow struct {
		Repos map[string]struct {
			Worker string            `json:"worker"`
			Gates  map[string]string `json:"gates"`
		} `json:"repos"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &flow) != nil || flow.Repos["new-api"].Gates["qa"] != "new-api-qa" {
		t.Fatalf("flow: code=%d out=%q", code, out)
	}

	r.cmds = nil
	code, out, errOut = h.run("project", "arm", "--root", root, "trabajo/CLANK/API", "--worktrees", "2", "--branch", "feat/x", "--dry-run")
	if code != 0 || len(r.cmds) != 2 || r.cmds[1].Args[1] != "new-api@feat/x-2" || !strings.Contains(out, "$ herdr-flow arm") {
		t.Fatalf("arm: code=%d cmds=%#v stderr=%q", code, r.cmds, errOut)
	}
}

func TestProjectErrors(t *testing.T) {
	root := t.TempDir()
	h := harness{env: map[string]string{"MOB_GLOBAL_DIR": t.TempDir()}}
	for _, args := range [][]string{
		{"project"},
		{"project", "bogus"},
		{"project", "add", "--root", root, "trabajo/X"},
		{"project", "add", "--root", root, "trabajo/X", "--existing", "/a", "--greenfield", "/b"},
	} {
		if code, _, errOut := h.run(args...); code != 2 || !strings.Contains(errOut, "usage: mob") {
			t.Errorf("%v: code=%d stderr=%q", args, code, errOut)
		}
	}
	if code, _, errOut := h.run("project", "flow", "--root", root, "trabajo/NOPE"); code != 1 || !strings.Contains(errOut, "not a project") {
		t.Errorf("flow unknown: code=%d stderr=%q", code, errOut)
	}
}
