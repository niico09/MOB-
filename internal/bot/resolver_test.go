package bot_test

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"mob/internal/bot"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

// projectFS mirrors the README example tree.
func projectFS() fstest.MapFS {
	return fstest.MapFS{
		"mob.toml":                                      file("inherit_global = true\n"),
		"shared/skills/summarize.md":                    file("shared summarize"),
		"shared/skills/budget.md":                       file("shared budget"),
		"personales/familia/index.md":                   file("members: 4"),
		"personales/familia/mob.toml":                   file("[[mcp]]\nname = \"gcal\"\ncommand = \"gcal-mcp\"\n"),
		"personales/familia/ingresos/index.md":          file("income context"),
		"personales/familia/ingresos/tracking/skill.md": file("tracking skill"),
		"personales/familia/ingresos/ahorros/excel":     file("xls"),
		"personales/familia/ingresos/skills/budget.md":  file("local budget"),
		"trabajo/DUCE/BE/skills/review/skill.md":        file("review skill"),
		"trabajo/DUCE/BE/mob.toml":                      file("inherit_global = false\n"),
		"trabajo/DUCE/FE/skills/lint.md":                file("lint"),
	}
}

func globalFS() fstest.MapFS {
	return fstest.MapFS{
		"index.md":            file("global prefs"),
		"skills/summarize.md": file("global summarize"),
		"skills/commit.md":    file("global commit"),
	}
}

func newResolver(t *testing.T) *bot.Resolver {
	t.Helper()
	tree, err := bot.Scan(projectFS())
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	global, err := bot.LoadGlobal(globalFS())
	if err != nil {
		t.Fatalf("load global: %v", err)
	}
	r, err := bot.NewResolver(tree, global)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	return r
}

func skillIndex(res bot.Resolution) map[string]bot.Skill {
	out := map[string]bot.Skill{}
	for _, s := range res.Skills {
		out[s.Name] = s
	}
	return out
}

func TestScanListsBotsOfBothFamiliesAndSkipsSkillDirs(t *testing.T) {
	tree, err := bot.Scan(projectFS())
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, n := range tree.Nodes() {
		paths = append(paths, n.Path)
	}
	want := []string{
		"personales", "personales/familia", "personales/familia/ingresos",
		"personales/familia/ingresos/ahorros",
		"trabajo", "trabajo/DUCE", "trabajo/DUCE/BE", "trabajo/DUCE/FE",
	}
	if len(paths) != len(want) {
		t.Fatalf("got %v, want %v", paths, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("got %v, want %v", paths, want)
		}
	}
	n, _ := tree.Get("trabajo/DUCE/BE")
	if n.Family != bot.Work {
		t.Fatalf("family = %q, want %q", n.Family, bot.Work)
	}
}

func TestResolveComposesContextGeneralToSpecific(t *testing.T) {
	res, err := newResolver(t).Resolve("personales/familia/ingresos", bot.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range res.Context {
		got = append(got, l.Source)
	}
	want := []string{"global", "personales/familia", "personales/familia/ingresos"}
	if len(got) != len(want) {
		t.Fatalf("context sources = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("context sources = %v, want %v", got, want)
		}
	}
}

func TestResolveSkillPrecedenceNearestWins(t *testing.T) {
	res, err := newResolver(t).Resolve("personales/familia/ingresos", bot.Options{})
	if err != nil {
		t.Fatal(err)
	}
	skills := skillIndex(res)
	cases := map[string]bot.Source{
		"budget":    bot.SourceLocal,  // local beats shared
		"tracking":  bot.SourceLocal,  // child dir with skill.md
		"summarize": bot.SourceShared, // shared beats global
		"commit":    bot.SourceGlobal,
	}
	for name, src := range cases {
		s, ok := skills[name]
		if !ok {
			t.Fatalf("missing skill %q in %v", name, res.Skills)
		}
		if s.Source != src {
			t.Errorf("skill %q source = %q, want %q", name, s.Source, src)
		}
	}
	if got := skills["budget"].Path; got != "personales/familia/ingresos/skills/budget.md" {
		t.Errorf("budget path = %q", got)
	}
}

func TestResolveInheritsAncestorSkillsAndMCP(t *testing.T) {
	res, err := newResolver(t).Resolve("personales/familia/ingresos/ahorros", bot.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, ok := skillIndex(res)["tracking"]
	if !ok || s.Source != bot.SourceInherited || s.Owner != "personales/familia/ingresos" {
		t.Fatalf("tracking = %+v, want inherited from ingresos", s)
	}
	if len(res.MCP) != 1 || res.MCP[0].Name != "gcal" || res.MCP[0].Command != "gcal-mcp" {
		t.Fatalf("mcp = %+v, want gcal inherited", res.MCP)
	}
}

func TestResolveGlobalToggle(t *testing.T) {
	r := newResolver(t)

	byConfig, err := r.Resolve("trabajo/DUCE/BE", bot.Options{})
	if err != nil {
		t.Fatal(err)
	}
	byFlag, err := r.Resolve("trabajo/DUCE/FE", bot.Options{DisableGlobal: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, res := range map[string]bot.Resolution{"config": byConfig, "flag": byFlag} {
		if res.InheritGlobal {
			t.Errorf("%s: InheritGlobal = true", name)
		}
		for _, s := range res.Skills {
			if s.Source == bot.SourceGlobal {
				t.Errorf("%s: unexpected global skill %q", name, s.Name)
			}
		}
		for _, l := range res.Context {
			if l.Source == "global" {
				t.Errorf("%s: unexpected global context", name)
			}
		}
	}
	// Shared skills stay available when global is off.
	if _, ok := skillIndex(byConfig)["summarize"]; !ok {
		t.Error("shared skill missing with global disabled")
	}
}

func TestResolveUnknownBot(t *testing.T) {
	_, err := newResolver(t).Resolve("trabajo/NOPE", bot.Options{})
	if !errors.Is(err, bot.ErrBotNotFound) {
		t.Fatalf("err = %v, want ErrBotNotFound", err)
	}
}

func TestScanRejectsInvalidConfig(t *testing.T) {
	fsys := fstest.MapFS{"trabajo/X/mob.toml": file("inherit_global = ")}
	if _, err := bot.Scan(fsys); err == nil {
		t.Fatal("expected config parse error")
	}
}

func TestResolveWithoutGlobalDir(t *testing.T) {
	tree, err := bot.Scan(projectFS())
	if err != nil {
		t.Fatal(err)
	}
	global, err := bot.LoadGlobal(nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := bot.NewResolver(tree, global)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Resolve("personales/familia", bot.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Context) != 1 {
		t.Fatalf("context = %+v, want only familia", res.Context)
	}
}

func TestResolveProviderAndModelNearestWins(t *testing.T) {
	fsys := fstest.MapFS{
		"mob.toml":              file("provider = \"claude\"\nmodel = \"root-model\"\n"),
		"trabajo/DUCE/mob.toml": file("provider = \"codex\"\n"),
		"trabajo/DUCE/BE/x.md":  file("x"),
		"personales/a/index.md": file("a"),
	}
	tree, err := bot.Scan(fsys)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := bot.NewResolver(tree, bot.GlobalScope{})
	be, _ := r.Resolve("trabajo/DUCE/BE", bot.Options{})
	if be.Provider != "codex" || be.Model != "root-model" {
		t.Errorf("BE provider/model = %q/%q, want codex/root-model", be.Provider, be.Model)
	}
	a, _ := r.Resolve("personales/a", bot.Options{})
	if a.Provider != "claude" {
		t.Errorf("a provider = %q, want claude", a.Provider)
	}
}

func TestResolveAllowFromAccumulatesAlongChain(t *testing.T) {
	fsys := fstest.MapFS{
		"mob.toml":                 file("allow_from = [\"personales/root\"]\n"),
		"trabajo/mob.toml":         file("allow_from = [\"personales/a\"]\n"),
		"trabajo/DUCE/mob.toml":    file("allow_from = [\"personales/a\", \"personales/b\"]\n"),
		"trabajo/DUCE/BE/index.md": file("x"),
	}
	tree, err := bot.Scan(fsys)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := bot.NewResolver(tree, bot.GlobalScope{})
	res, _ := r.Resolve("trabajo/DUCE/BE", bot.Options{})
	want := []string{"personales/a", "personales/b", "personales/root"}
	if len(res.AllowFrom) != len(want) {
		t.Fatalf("allow_from = %v, want %v", res.AllowFrom, want)
	}
	for i := range want {
		if res.AllowFrom[i] != want[i] {
			t.Fatalf("allow_from = %v, want %v", res.AllowFrom, want)
		}
	}
}

func TestTreeSharedReturnsSharedSkills(t *testing.T) {
	tree, err := bot.Scan(projectFS())
	if err != nil {
		t.Fatal(err)
	}
	shared := tree.Shared()
	if len(shared) != 2 {
		t.Fatalf("shared skills = %+v, want budget and summarize", shared)
	}
	for _, skill := range shared {
		if skill.Source != bot.SourceShared || !strings.HasPrefix(skill.Path, "shared/skills/") {
			t.Errorf("shared skill = %+v", skill)
		}
	}
	shared[0].Name = "changed"
	if tree.Shared()[0].Name == "changed" {
		t.Fatal("Shared exposed the tree's internal slice")
	}
}
