package project_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mob/internal/process"
	"mob/internal/project"
)

type fakeGit struct {
	repos map[string]bool
	inits []string
}

func (g *fakeGit) IsRepo(_ context.Context, path string) bool { return g.repos[path] }

func (g *fakeGit) Init(_ context.Context, path, branch string) error {
	g.inits = append(g.inits, path+"@"+branch)
	return nil
}

func setup(t *testing.T) (*project.Service, *fakeGit, string, string) {
	t.Helper()
	root, repos := t.TempDir(), t.TempDir()
	existing := filepath.Join(repos, "Fixy-BE")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	g := &fakeGit{repos: map[string]bool{existing: true}}
	s, err := project.NewService(root, g)
	if err != nil {
		t.Fatal(err)
	}
	return s, g, root, repos
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAddExistingWritesBotWithDefaults(t *testing.T) {
	s, g, root, repos := setup(t)
	repo := filepath.Join(repos, "Fixy-BE")
	p, err := s.Add(context.Background(), project.AddRequest{Bot: "trabajo/DUCE/BE", Kind: project.Existing, Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if p.FlowKey != "fixy-be" || p.BaseBranch != "main" || !reflect.DeepEqual(p.Workers, []string{"dev", "qa", "tst"}) {
		t.Fatalf("defaults not applied: %+v", p)
	}
	if len(g.inits) != 0 {
		t.Errorf("existing project must not run git init: %v", g.inits)
	}
	if idx := read(t, filepath.Join(root, "trabajo/DUCE/BE/index.md")); !strings.Contains(idx, repo) {
		t.Errorf("index.md = %q", idx)
	}
	loaded, err := s.Load("trabajo/DUCE/BE")
	if err != nil || !reflect.DeepEqual(loaded, p) {
		t.Fatalf("Load = %+v, %v; want %+v", loaded, err, p)
	}
}

func TestAddKeepsExistingFilesAndAppendsSection(t *testing.T) {
	s, _, root, repos := setup(t)
	dir := filepath.Join(root, "trabajo/DUCE/BE")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "index.md"), []byte("hand written"), 0o644)
	os.WriteFile(filepath.Join(dir, "mob.toml"), []byte("provider = \"codex\"\n\n[[mcp]]\nname = \"gh\"\ncommand = \"gh-mcp\"\n"), 0o644)

	if _, err := s.Add(context.Background(), project.AddRequest{Bot: "trabajo/DUCE/BE", Kind: project.Existing, Repo: filepath.Join(repos, "Fixy-BE")}); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, "index.md")) != "hand written" {
		t.Error("index.md was overwritten")
	}
	cfg := read(t, filepath.Join(dir, "mob.toml"))
	if !strings.HasPrefix(cfg, "provider = \"codex\"") || !strings.Contains(cfg, "[project]") {
		t.Errorf("mob.toml = %q", cfg)
	}
}

func TestAddGreenfieldCreatesAndInitsRepo(t *testing.T) {
	s, g, _, repos := setup(t)
	repo := filepath.Join(repos, "new-api")
	p, err := s.Add(context.Background(), project.AddRequest{
		Bot: "trabajo/CLANK/API", Kind: project.Greenfield, Repo: repo, BaseBranch: "develop", Workers: []string{"dev", "review"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(repo); err != nil || !info.IsDir() {
		t.Fatalf("repo dir not created: %v", err)
	}
	if !reflect.DeepEqual(g.inits, []string{repo + "@develop"}) {
		t.Errorf("inits = %v", g.inits)
	}
	if p.Kind != project.Greenfield || p.FlowKey != "new-api" {
		t.Errorf("project = %+v", p)
	}
}

func TestAddRejectsInvalidRequests(t *testing.T) {
	s, _, _, repos := setup(t)
	existing := filepath.Join(repos, "Fixy-BE")
	notRepo := t.TempDir()
	nonEmpty := t.TempDir()
	os.WriteFile(filepath.Join(nonEmpty, "x"), []byte("x"), 0o644)
	cases := map[string]project.AddRequest{
		"personal bot":         {Bot: "personales/familia", Kind: project.Existing, Repo: existing},
		"family root":          {Bot: "trabajo", Kind: project.Existing, Repo: existing},
		"bad kind":             {Bot: "trabajo/A", Kind: "other", Repo: existing},
		"relative repo":        {Bot: "trabajo/A", Kind: project.Existing, Repo: "repo"},
		"existing not a repo":  {Bot: "trabajo/A", Kind: project.Existing, Repo: notRepo},
		"greenfield not empty": {Bot: "trabajo/A", Kind: project.Greenfield, Repo: nonEmpty},
		"duplicate worker":     {Bot: "trabajo/A", Kind: project.Existing, Repo: existing, Workers: []string{"dev", "dev"}},
		"invalid worker name":  {Bot: "trabajo/A", Kind: project.Existing, Repo: existing, Workers: []string{"Dev QA"}},
		"invalid flow key":     {Bot: "trabajo/A", Kind: project.Existing, Repo: existing, FlowKey: "Bad Key"},
		"path escapes trabajo": {Bot: "trabajo/../personales/x", Kind: project.Existing, Repo: existing},
	}
	for name, req := range cases {
		if _, err := s.Add(context.Background(), req); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestAddTwiceFails(t *testing.T) {
	s, _, _, repos := setup(t)
	req := project.AddRequest{Bot: "trabajo/DUCE/BE", Kind: project.Existing, Repo: filepath.Join(repos, "Fixy-BE")}
	if _, err := s.Add(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(context.Background(), req); !errors.Is(err, project.ErrAlreadyProject) {
		t.Fatalf("err = %v, want ErrAlreadyProject", err)
	}
}

func TestListAndLoadErrors(t *testing.T) {
	s, _, root, repos := setup(t)
	os.MkdirAll(filepath.Join(root, "trabajo/DUCE/docs"), 0o755)
	s.Add(context.Background(), project.AddRequest{Bot: "trabajo/DUCE/BE", Kind: project.Existing, Repo: filepath.Join(repos, "Fixy-BE")})
	s.Add(context.Background(), project.AddRequest{Bot: "trabajo/CLANK/API", Kind: project.Greenfield, Repo: filepath.Join(repos, "api")})

	ps, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Bot != "trabajo/CLANK/API" || ps[1].Bot != "trabajo/DUCE/BE" {
		t.Fatalf("list = %+v", ps)
	}
	if _, err := s.Load("trabajo/DUCE/docs"); !errors.Is(err, project.ErrNotProject) {
		t.Errorf("err = %v, want ErrNotProject", err)
	}
}

func sample() project.Project {
	return project.Project{Bot: "trabajo/DUCE/BE", Config: project.Config{
		Kind: project.Existing, Repo: "/repos/Fixy-BE", FlowKey: "fixy-be", BaseBranch: "main",
		Workers: []string{"dev", "qa", "tst"},
	}}
}

func TestFlowEntryMapsWorkersToHerdrFlow(t *testing.T) {
	got := project.FlowEntry(sample())
	want := project.FlowRepo{
		Workspace: "Fixy-BE", Path: "/repos/Fixy-BE", Layout: "flow-fixy-be", Worker: "fixy-be-1",
		Gates: map[string]string{"qa": "fixy-be-qa", "tst": "fixy-be-tst"}, BaseBranch: "main",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entry = %+v\nwant %+v", got, want)
	}
}

func TestArmCommands(t *testing.T) {
	p := sample()
	cmd := func(key string, extra ...string) process.Command {
		return process.Command{Name: "herdr-flow", Args: append([]string{"arm", key, "--base", "main"}, extra...), Dir: "/repos/Fixy-BE"}
	}
	cases := []struct {
		name string
		opts project.ArmOptions
		want []process.Command
	}{
		{"default", project.ArmOptions{}, []process.Command{cmd("fixy-be")}},
		{"branch", project.ArmOptions{Branch: "feat/x"}, []process.Command{cmd("fixy-be@feat/x")}},
		{"parallel", project.ArmOptions{Branch: "feat/x", Worktrees: 2, DryRun: true}, []process.Command{
			cmd("fixy-be@feat/x-1", "--dry-run"), cmd("fixy-be@feat/x-2", "--dry-run"),
		}},
	}
	for _, c := range cases {
		got, err := project.ArmCommands(p, c.opts)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %#v\nwant %#v", c.name, got, c.want)
		}
	}
	if _, err := project.ArmCommands(p, project.ArmOptions{Worktrees: 2}); !errors.Is(err, project.ErrBranchRequired) {
		t.Errorf("parallel without branch: err = %v", err)
	}
	if _, err := project.ArmCommands(p, project.ArmOptions{Worktrees: -1}); err == nil {
		t.Error("negative worktrees: expected error")
	}
}

func TestGitCLIUsesRunner(t *testing.T) {
	r := &recordRunner{}
	g := project.GitCLI{Runner: r}
	g.IsRepo(context.Background(), "/r")
	g.Init(context.Background(), "/r", "main")
	want := []process.Command{
		{Name: "git", Args: []string{"-C", "/r", "rev-parse", "--git-dir"}},
		{Name: "git", Args: []string{"init", "-b", "main", "/r"}},
	}
	if !reflect.DeepEqual(r.cmds, want) {
		t.Fatalf("cmds = %#v", r.cmds)
	}
}

type recordRunner struct{ cmds []process.Command }

func (r *recordRunner) Run(_ context.Context, c process.Command) (string, error) {
	r.cmds = append(r.cmds, c)
	return "", nil
}

func TestFlowEntryWithoutWorkersDoesNotPanic(t *testing.T) {
	p := sample()
	p.Workers = nil
	if got := project.FlowEntry(p); len(got.Gates) != 0 || got.Worker != "fixy-be-1" {
		t.Fatalf("entry = %+v", got)
	}
}
