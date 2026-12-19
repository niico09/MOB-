package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mob/internal/process"
)

type recordRunner struct{ cmds []process.Command }

func (r *recordRunner) Run(_ context.Context, c process.Command) (string, error) {
	r.cmds = append(r.cmds, c)
	return "ok\n", nil
}

func TestUIBackendAgainstRealTree(t *testing.T) {
	root := t.TempDir()
	write := func(p, c string) {
		full := filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte(c), 0o644)
	}
	write("personales/familia/index.md", "fam")
	write("trabajo/DUCE/BE/mob.toml", "[project]\nkind = \"existing\"\nrepo = \"/repos/be\"\nflow_key = \"be\"\nbase_branch = \"main\"\nworkers = [\"dev\", \"qa\"]\n")

	r := &recordRunner{}
	app := &App{Getenv: func(k string) string {
		if k == "MOB_GLOBAL_DIR" {
			return root + "/no-global"
		}
		return ""
	}, Runner: r}
	f := newFlags("ui")
	f.root = root
	b := &uiBackend{app: app, flags: f}

	bots, err := b.Bots()
	if err != nil || len(bots) != 5 {
		t.Fatalf("bots = %v, %v", bots, err)
	}
	d, err := b.Details("personales/familia")
	if err != nil || d.Project != nil || d.Resolution.Context[0].Content != "fam" {
		t.Fatalf("familia details = %+v, %v", d, err)
	}
	d, err = b.Details("trabajo/DUCE/BE")
	if err != nil || d.Project == nil || d.Project.FlowKey != "be" {
		t.Fatalf("BE details = %+v, %v", d, err)
	}
	out, err := b.Arm(context.Background(), "trabajo/DUCE/BE", true)
	if err != nil || !strings.Contains(out, "$ herdr-flow arm be --base main --dry-run") || len(r.cmds) != 1 {
		t.Fatalf("arm out=%q err=%v cmds=%v", out, err, r.cmds)
	}
	if logs, err := b.Log("trabajo/DUCE/BE"); err != nil || len(logs) != 0 {
		t.Fatalf("log = %v, %v", logs, err)
	}
	if _, err := b.NewChat("personales/familia"); err != nil {
		t.Fatal(err)
	}
}
