package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mob/internal/bot"
	"mob/internal/cli"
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

func run(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	getenv := func(k string) string { return env[k] }
	code := cli.Run(args, &out, &errb, getenv)
	return code, out.String(), errb.String()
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
