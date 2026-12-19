package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mob/internal/bot"
	"mob/internal/bus"
	"mob/internal/process"
	"mob/internal/web"
)

type runResult struct {
	out string
	err error
}

type fakeRunner struct {
	mu              sync.Mutex
	calls           []process.Command
	providerResults []runResult
	armOutput       string
	armErr          error
	hold            chan struct{}
	started         chan struct{}
	startOnce       sync.Once
}

func (f *fakeRunner) Run(_ context.Context, c process.Command) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
	switch c.Name {
	case "claude", "codex", "opencode":
		if f.started != nil {
			f.startOnce.Do(func() { close(f.started) })
		}
		if f.hold != nil {
			<-f.hold
		}
		if len(f.providerResults) == 0 {
			return "ok", nil
		}
		r := f.providerResults[0]
		f.providerResults = f.providerResults[1:]
		return r.out, r.err
	case "herdr-flow":
		return f.armOutput, f.armErr
	default:
		return "", nil
	}
}

func (f *fakeRunner) addResults(results ...runResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.providerResults = append(f.providerResults, results...)
}

func (f *fakeRunner) commands(name string) []process.Command {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []process.Command
	for _, c := range f.calls {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}

type fixture struct {
	root   string
	global string
	home   string
	repo   string
	runner *fakeRunner
}

func newFixture(t *testing.T, allowPersonal bool) fixture {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(t.TempDir(), "duce-be")
	allow := ""
	if allowPersonal {
		allow = "allow_from = [\"personales/familia\"]\n"
	}
	files := map[string]string{
		"mob.toml":                               "provider = \"codex\"\nmodel = \"root-model\"\n",
		"shared/skills/excel.md":                 "excel skill",
		"personales/familia/index.md":            "family context",
		"personales/familia/skills/budget.md":    "budget skill",
		"personales/familia/ingresos/index.md":   "income context",
		"trabajo/DUCE/FE/index.md":               "frontend context",
		"trabajo/DUCE/BE/index.md":               "backend context",
		"trabajo/DUCE/BE/mob.toml":               fmt.Sprintf("provider = \"claude\"\nmodel = \"be-model\"\n%s[project]\nkind = \"existing\"\nrepo = %q\nflow_key = \"duce-be\"\nbase_branch = \"main\"\nworkers = [\"dev\", \"qa\", \"tst\"]\n", allow, repo),
		"trabajo/DUCE/BE/skills/review/skill.md": "review skill",
	}
	for name, content := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	global := t.TempDir()
	for name, content := range map[string]string{
		"index.md":          "# Alcance global\n\npreferences",
		"skills/resumen.md": "summary skill",
	} {
		full := filepath.Join(global, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return fixture{root: root, global: global, home: t.TempDir(), repo: repo, runner: &fakeRunner{}}
}

func (f fixture) deps() web.Deps {
	return web.Deps{
		Root:   f.root,
		Runner: f.runner,
		Getenv: func(key string) string {
			switch key {
			case "MOB_GLOBAL_DIR":
				return f.global
			case "HOME":
				return f.home
			default:
				return ""
			}
		},
		LookPath: func(name string) (string, error) {
			if name == "opencode" {
				return "", errors.New("not installed")
			}
			return "/usr/bin/" + name, nil
		},
	}
}

func newHandler(t *testing.T, f fixture) http.Handler {
	t.Helper()
	h, err := web.Handler(f.deps())
	if err != nil {
		t.Fatalf("Handler: %v", err)
	}
	return h
}

func perform(t *testing.T, h http.Handler, method, target string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	req.Host = "127.0.0.1:7788"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func callJSON(t *testing.T, h http.Handler, method, target string, body any, wantStatus int) []byte {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	rec := perform(t, h, method, target, raw)
	if rec.Code != wantStatus {
		t.Fatalf("%s %s: status = %d, want %d; body = %s", method, target, rec.Code, wantStatus, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func decodeResponse[T any](t *testing.T, data []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("decode response: %v\n%s", err, data)
	}
	return v
}

type projectView struct {
	Bot        string   `json:"bot"`
	Kind       string   `json:"kind"`
	Repo       string   `json:"repo"`
	FlowKey    string   `json:"flow_key"`
	BaseBranch string   `json:"base_branch"`
	Workers    []string `json:"workers"`
}

func TestOverviewUsesRealTreeGlobalProjectsProvidersAndLog(t *testing.T) {
	f := newFixture(t, true)
	h := newHandler(t, f)
	type botView struct {
		Path   string `json:"path"`
		Family string `json:"family"`
		Name   string `json:"name"`
	}
	type overview struct {
		Root               string          `json:"root"`
		GlobalDir          string          `json:"globalDir"`
		GlobalExists       bool            `json:"globalExists"`
		GlobalIndex        string          `json:"globalIndex"`
		GlobalSkills       []bot.Skill     `json:"globalSkills"`
		SharedSkills       []bot.Skill     `json:"sharedSkills"`
		Providers          []string        `json:"providers"`
		ProvidersAvailable map[string]bool `json:"providersAvailable"`
		Bots               []botView       `json:"bots"`
		Projects           []projectView   `json:"projects"`
		Messages           []bus.Envelope  `json:"messages"`
	}
	o := decodeResponse[overview](t, callJSON(t, h, http.MethodGet, "/api/overview", nil, http.StatusOK))
	absRoot, _ := filepath.Abs(f.root)
	if o.Root != absRoot || o.GlobalDir != f.global || !o.GlobalExists || !strings.Contains(o.GlobalIndex, "Alcance global") {
		t.Fatalf("overview roots/global = %+v", o)
	}
	if len(o.GlobalSkills) != 1 || o.GlobalSkills[0].Name != "resumen" || o.GlobalSkills[0].Source != bot.SourceGlobal {
		t.Errorf("globalSkills = %+v", o.GlobalSkills)
	}
	if len(o.SharedSkills) != 1 || o.SharedSkills[0].Name != "excel" || o.SharedSkills[0].Source != bot.SourceShared {
		t.Errorf("sharedSkills = %+v", o.SharedSkills)
	}
	if strings.Join(o.Providers, ",") != "claude,codex,opencode" || !o.ProvidersAvailable["claude"] || !o.ProvidersAvailable["codex"] || o.ProvidersAvailable["opencode"] {
		t.Errorf("providers = %v, available = %v", o.Providers, o.ProvidersAvailable)
	}
	wantBots := []string{"personales", "personales/familia", "personales/familia/ingresos", "trabajo", "trabajo/DUCE", "trabajo/DUCE/BE", "trabajo/DUCE/FE"}
	if len(o.Bots) != len(wantBots) {
		t.Fatalf("bots = %+v", o.Bots)
	}
	for i, want := range wantBots {
		if o.Bots[i].Path != want {
			t.Errorf("bot %d = %q, want %q", i, o.Bots[i].Path, want)
		}
	}
	if len(o.Projects) != 1 || o.Projects[0].Bot != "trabajo/DUCE/BE" || o.Projects[0].FlowKey != "duce-be" || o.Projects[0].Repo != f.repo || len(o.Projects[0].Workers) != 3 {
		t.Errorf("projects = %+v", o.Projects)
	}
	if o.Messages == nil || len(o.Messages) != 0 {
		t.Errorf("messages = %#v, want non-nil empty array", o.Messages)
	}
}

func TestOverviewReportsMissingGlobalDirectory(t *testing.T) {
	f := newFixture(t, false)
	f.global = filepath.Join(t.TempDir(), "missing")
	h := newHandler(t, f)
	var o struct {
		GlobalDir    string `json:"globalDir"`
		GlobalExists bool   `json:"globalExists"`
		GlobalSkills []any  `json:"globalSkills"`
	}
	data := callJSON(t, h, http.MethodGet, "/api/overview", nil, http.StatusOK)
	if err := json.Unmarshal(data, &o); err != nil {
		t.Fatal(err)
	}
	if o.GlobalDir != f.global || o.GlobalExists || o.GlobalSkills == nil || len(o.GlobalSkills) != 0 {
		t.Fatalf("missing global response = %+v", o)
	}
}

func TestBotResolutionNoGlobalAndProjectDetails(t *testing.T) {
	f := newFixture(t, true)
	h := newHandler(t, f)
	type details struct {
		Resolution bot.Resolution `json:"resolution"`
		Project    *struct {
			projectView
			Flow struct {
				Worker string            `json:"worker"`
				Gates  map[string]string `json:"gates"`
			} `json:"flow"`
		} `json:"project"`
	}
	d := decodeResponse[details](t, callJSON(t, h, http.MethodGet, "/api/bot?path=personales/familia", nil, http.StatusOK))
	if d.Project != nil || !d.Resolution.InheritGlobal || len(d.Resolution.Context) == 0 || d.Resolution.Context[0].Source != "global" {
		t.Fatalf("family resolution = %+v", d)
	}
	d = decodeResponse[details](t, callJSON(t, h, http.MethodGet, "/api/bot?path=personales/familia&noGlobal=1", nil, http.StatusOK))
	if d.Resolution.InheritGlobal {
		t.Error("noGlobal resolution still inherits global")
	}
	for _, layer := range d.Resolution.Context {
		if layer.Source == "global" {
			t.Errorf("noGlobal context includes global: %+v", d.Resolution.Context)
		}
	}
	foundShared := false
	for _, skill := range d.Resolution.Skills {
		if skill.Name == "excel" && skill.Source == bot.SourceShared {
			foundShared = true
		}
	}
	if !foundShared {
		t.Errorf("shared skill missing with noGlobal: %+v", d.Resolution.Skills)
	}
	d = decodeResponse[details](t, callJSON(t, h, http.MethodGet, "/api/bot?path=trabajo/DUCE/BE", nil, http.StatusOK))
	if d.Project == nil || d.Project.FlowKey != "duce-be" || d.Project.Flow.Worker != "duce-be-1" || d.Project.Flow.Gates["qa"] != "duce-be-qa" {
		t.Fatalf("project details = %+v", d.Project)
	}
	for _, target := range []string{"/api/bot?path=trabajo/NOPE", "/api/bot?path=../../etc"} {
		e := decodeResponse[map[string]string](t, callJSON(t, h, http.MethodGet, target, nil, http.StatusNotFound))
		if e["error"] != "bot not found" {
			t.Errorf("%s error = %q", target, e["error"])
		}
	}
}

func TestChatReusesSessionAndFailedTurnDoesNotEnterHistory(t *testing.T) {
	f := newFixture(t, true)
	f.runner.addResults(
		runResult{out: "A1"},
		runResult{err: errors.New("provider unavailable")},
		runResult{out: "A3"},
		runResult{out: "A4"},
	)
	h := newHandler(t, f)
	chatRequest := func(message string) map[string]any {
		return map[string]any{"bot": "personales/familia", "message": message, "provider": "claude", "model": "request-model", "noGlobal": false}
	}
	first := decodeResponse[map[string]string](t, callJSON(t, h, http.MethodPost, "/api/chat", chatRequest("first"), http.StatusOK))
	if first["reply"] != "A1" {
		t.Fatalf("first reply = %q", first["reply"])
	}
	e := decodeResponse[map[string]string](t, callJSON(t, h, http.MethodPost, "/api/chat", chatRequest("bad"), http.StatusBadGateway))
	if !strings.Contains(e["error"], "provider unavailable") {
		t.Fatalf("provider error = %q", e["error"])
	}
	third := decodeResponse[map[string]string](t, callJSON(t, h, http.MethodPost, "/api/chat", chatRequest("after"), http.StatusOK))
	if third["reply"] != "A3" {
		t.Fatalf("third reply = %q", third["reply"])
	}
	calls := f.runner.commands("claude")
	if len(calls) != 3 {
		t.Fatalf("claude calls = %d, want 3", len(calls))
	}
	if !containsArgPair(calls[0].Args, "--model", "request-model") || !filepath.IsAbs(calls[0].Dir) {
		t.Errorf("chat command = %#v", calls[0])
	}
	prompt := calls[2].Stdin
	if !strings.Contains(prompt, "User: first\nAssistant: A1") || !strings.Contains(prompt, "User: after") {
		t.Errorf("history missing from third prompt: %q", prompt)
	}
	if strings.Contains(prompt, "bad") || strings.Contains(prompt, "provider unavailable") {
		t.Errorf("failed turn entered history: %q", prompt)
	}
	reset := decodeResponse[map[string]bool](t, callJSON(t, h, http.MethodPost, "/api/chat/reset", chatRequest(""), http.StatusOK))
	if !reset["ok"] {
		t.Fatalf("reset = %v", reset)
	}
	callJSON(t, h, http.MethodPost, "/api/chat", chatRequest("fresh"), http.StatusOK)
	calls = f.runner.commands("claude")
	if len(calls) != 4 || calls[3].Stdin != "fresh" {
		t.Errorf("session was not reset: calls = %d, prompt = %q", len(calls), calls[len(calls)-1].Stdin)
	}
}

func TestChatUsesBotProviderModelAndRejectsUnknownBot(t *testing.T) {
	f := newFixture(t, true)
	f.runner.addResults(runResult{out: "backend answer"})
	h := newHandler(t, f)
	callJSON(t, h, http.MethodPost, "/api/chat", map[string]any{"bot": "trabajo/DUCE/BE", "message": "hello"}, http.StatusOK)
	calls := f.runner.commands("claude")
	if len(calls) != 1 || !containsArgPair(calls[0].Args, "--model", "be-model") {
		t.Fatalf("resolved provider/model calls = %#v", calls)
	}
	e := decodeResponse[map[string]string](t, callJSON(t, h, http.MethodPost, "/api/chat", map[string]any{"bot": "trabajo/NOPE", "message": "hello"}, http.StatusNotFound))
	if e["error"] != "bot not found" {
		t.Fatalf("unknown bot error = %q", e["error"])
	}
}

func TestArmRunsCommandsAndMapsValidationErrors(t *testing.T) {
	f := newFixture(t, true)
	f.runner.armOutput = "armed\n"
	h := newHandler(t, f)
	type armResponse struct {
		Commands []string `json:"commands"`
		Output   string   `json:"output"`
		Error    string   `json:"error"`
	}
	a := decodeResponse[armResponse](t, callJSON(t, h, http.MethodPost, "/api/arm", map[string]any{"bot": "trabajo/DUCE/BE", "worktrees": 2, "branch": "feat/x", "dryRun": true}, http.StatusOK))
	if len(a.Commands) != 2 || a.Commands[0] != "herdr-flow arm duce-be@feat/x-1 --base main --dry-run" || a.Commands[1] != "herdr-flow arm duce-be@feat/x-2 --base main --dry-run" {
		t.Fatalf("commands = %v", a.Commands)
	}
	if a.Error != "" || strings.Count(a.Output, "$ herdr-flow arm") != 2 || strings.Count(a.Output, "armed\n") != 2 {
		t.Fatalf("arm response = %+v", a)
	}
	e := decodeResponse[map[string]string](t, callJSON(t, h, http.MethodPost, "/api/arm", map[string]any{"bot": "trabajo/DUCE/BE", "worktrees": 2}, http.StatusBadRequest))
	if e["error"] != "parallel worktrees need --branch" {
		t.Fatalf("branch error = %q", e["error"])
	}
	e = decodeResponse[map[string]string](t, callJSON(t, h, http.MethodPost, "/api/arm", map[string]any{"bot": "personales/familia", "worktrees": 1}, http.StatusNotFound))
	if e["error"] != "bot is not a project" {
		t.Fatalf("non-project error = %q", e["error"])
	}
}

func TestArmFailureReturnsPartialOutputWithHTTP200(t *testing.T) {
	f := newFixture(t, true)
	f.runner.armOutput = "partial\n"
	f.runner.armErr = errors.New("arm failed")
	h := newHandler(t, f)
	var a struct {
		Output string `json:"output"`
		Error  string `json:"error"`
	}
	data := callJSON(t, h, http.MethodPost, "/api/arm", map[string]any{"bot": "trabajo/DUCE/BE", "worktrees": 1, "dryRun": true}, http.StatusOK)
	if err := json.Unmarshal(data, &a); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.Output, "$ herdr-flow arm") || !strings.Contains(a.Output, "partial\n") || !strings.Contains(a.Error, "arm failed") {
		t.Fatalf("arm failure = %+v", a)
	}
}

func TestProjectAddExistingAndGreenfield(t *testing.T) {
	f := newFixture(t, true)
	h := newHandler(t, f)
	existing := decodeResponse[map[string]projectView](t, callJSON(t, h, http.MethodPost, "/api/projects", map[string]any{
		"bot": "trabajo/ATLAS/BE", "kind": "existing", "repo": "~/atlas-be",
	}, http.StatusCreated))["project"]
	if existing.Repo != filepath.Join(f.home, "atlas-be") || existing.FlowKey != "atlas-be" || existing.BaseBranch != "main" || strings.Join(existing.Workers, ",") != "dev,qa,tst" {
		t.Fatalf("existing project = %+v", existing)
	}
	greenRepo := filepath.Join(t.TempDir(), "new-api")
	green := decodeResponse[map[string]projectView](t, callJSON(t, h, http.MethodPost, "/api/projects", map[string]any{
		"bot": "trabajo/ATLAS/API", "kind": "greenfield", "repo": greenRepo, "workers": []string{"dev", "qa"},
	}, http.StatusCreated))["project"]
	if green.Repo != greenRepo || green.FlowKey != "new-api" || green.Kind != "greenfield" || strings.Join(green.Workers, ",") != "dev,qa" {
		t.Fatalf("greenfield project = %+v", green)
	}
	gitCalls := f.runner.commands("git")
	if len(gitCalls) != 2 || gitCalls[0].Args[0] != "-C" || gitCalls[1].Args[0] != "init" {
		t.Errorf("git calls = %#v", gitCalls)
	}
	e := decodeResponse[map[string]string](t, callJSON(t, h, http.MethodPost, "/api/projects", map[string]any{
		"bot": "trabajo/ATLAS/BE", "kind": "existing", "repo": "~/atlas-be",
	}, http.StatusBadRequest))
	if !strings.Contains(e["error"], "already a project") {
		t.Fatalf("duplicate error = %q", e["error"])
	}
}

func TestMessagesDeniedDeliveredFailedAndFiltered(t *testing.T) {
	f := newFixture(t, true)
	f.runner.addResults(runResult{out: "received"}, runResult{err: errors.New("receiver down")})
	h := newHandler(t, f)
	type sendResponse struct {
		Envelope bus.Envelope   `json:"envelope"`
		Messages []bus.Envelope `json:"messages"`
	}
	denied := decodeResponse[sendResponse](t, callJSON(t, h, http.MethodPost, "/api/messages", map[string]any{
		"from": "personales/familia/ingresos", "to": "trabajo/DUCE/FE", "message": "cross family", "trace": "denied-trace",
	}, http.StatusOK))
	if denied.Envelope.Status != bus.StatusDenied || len(denied.Messages) != 1 || denied.Messages[0].Status != bus.StatusDenied {
		t.Fatalf("denied response = %+v", denied)
	}
	if len(f.runner.commands("claude")) != 0 {
		t.Fatal("denied message invoked a provider")
	}
	delivered := decodeResponse[sendResponse](t, callJSON(t, h, http.MethodPost, "/api/messages", map[string]any{
		"from": "personales/familia/ingresos", "to": "trabajo/DUCE/BE", "message": "please review", "trace": "ok-trace",
	}, http.StatusOK))
	if delivered.Envelope.Status != bus.StatusReply || delivered.Envelope.Payload != "received" || len(delivered.Messages) != 2 || delivered.Messages[0].Status != bus.StatusDelivered || delivered.Messages[1].Status != bus.StatusReply {
		t.Fatalf("delivered response = %+v", delivered)
	}
	if delivered.Messages[0].Intent != bus.DefaultIntent {
		t.Errorf("default intent = %q", delivered.Messages[0].Intent)
	}
	calls := f.runner.commands("claude")
	if len(calls) != 1 || !strings.Contains(calls[0].Stdin, "please review") || !strings.Contains(calls[0].Stdin, "personales/familia/ingresos") {
		t.Fatalf("receiver provider call = %#v", calls)
	}
	failed := decodeResponse[sendResponse](t, callJSON(t, h, http.MethodPost, "/api/messages", map[string]any{
		"from": "personales/familia", "to": "trabajo/DUCE/BE", "message": "fail", "trace": "failed-trace",
	}, http.StatusOK))
	if failed.Envelope.Status != bus.StatusFailed || len(failed.Messages) != 1 || !strings.Contains(failed.Envelope.Error, "receiver down") {
		t.Fatalf("failed response = %+v", failed)
	}
	var filtered struct {
		Messages []bus.Envelope `json:"messages"`
	}
	data := callJSON(t, h, http.MethodGet, "/api/messages?trace=ok-trace", nil, http.StatusOK)
	if err := json.Unmarshal(data, &filtered); err != nil || len(filtered.Messages) != 2 {
		t.Fatalf("trace filter = %+v, %v", filtered, err)
	}
	data = callJSON(t, h, http.MethodGet, "/api/messages?bot=trabajo/DUCE/FE", nil, http.StatusOK)
	if err := json.Unmarshal(data, &filtered); err != nil || len(filtered.Messages) != 1 || filtered.Messages[0].TraceID != "denied-trace" {
		t.Fatalf("bot filter = %+v, %v", filtered, err)
	}
	for _, request := range []map[string]any{
		{"from": "personales/NOPE", "to": "trabajo/DUCE/BE", "message": "x"},
		{"from": "personales/familia", "to": "trabajo/NOPE", "message": "x"},
	} {
		e := decodeResponse[map[string]string](t, callJSON(t, h, http.MethodPost, "/api/messages", request, http.StatusNotFound))
		if e["error"] != "bot not found" {
			t.Errorf("unknown bot error = %q", e["error"])
		}
	}
	data = callJSON(t, h, http.MethodGet, "/api/messages", nil, http.StatusOK)
	if err := json.Unmarshal(data, &filtered); err != nil || len(filtered.Messages) != 4 {
		t.Fatalf("unknown bots changed the log: %+v, %v", filtered, err)
	}
}

func TestBadJSONBodyLimitMethodsAndStaticFiles(t *testing.T) {
	f := newFixture(t, true)
	h := newHandler(t, f)
	rec := perform(t, h, http.MethodPost, "/api/chat", []byte(`{"bot":`))
	if rec.Code != http.StatusBadRequest || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("bad JSON: status = %d, headers = %v, body = %s", rec.Code, rec.Header(), rec.Body.String())
	}
	tooLarge := []byte(`{"bot":"` + strings.Repeat("x", 1<<20) + `"}`)
	rec = perform(t, h, http.MethodPost, "/api/chat", tooLarge)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("large body status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = perform(t, h, http.MethodPost, "/api/overview", nil)
	if rec.Code != http.StatusMethodNotAllowed || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("method status = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, test := range []struct {
		path        string
		contentType string
	}{
		{"/", "text/html"},
		{"/static/app.css", "text/css"},
		{"/static/app.js", "javascript"},
	} {
		rec = perform(t, h, http.MethodGet, test.path, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), test.contentType) || rec.Body.Len() == 0 {
			t.Errorf("GET %s: status = %d, content-type = %q, bytes = %d", test.path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
		}
	}
}

func TestWebUIUsesMOBIconAndLoader(t *testing.T) {
	f := newFixture(t, true)
	h := newHandler(t, f)

	rec := perform(t, h, http.MethodGet, "/", nil)
	index := rec.Body.String()
	for _, want := range []string{
		`<link rel="icon" href="/static/mob-icon.svg" type="image/svg+xml">`,
		`<img class="brand-glyph" src="/static/mob-icon.svg" width="28" height="28" alt="">`,
	} {
		if rec.Code != http.StatusOK || !strings.Contains(index, want) {
			t.Errorf("GET / missing %q (status %d)", want, rec.Code)
		}
	}

	rec = perform(t, h, http.MethodGet, "/static/app.js", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/static/mob-loading.svg") {
		t.Errorf("GET /static/app.js must reference the animated loader (status %d)", rec.Code)
	}

	for _, path := range []string{"/static/mob-icon.svg", "/static/mob-icon-mono.svg", "/static/mob-loading.svg"} {
		rec = perform(t, h, http.MethodGet, path, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "image/svg+xml") || rec.Body.Len() == 0 {
			t.Errorf("GET %s: status = %d, content-type = %q, bytes = %d", path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
		}
	}
}

func containsArgPair(args []string, key, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == key && args[i+1] == value {
			return true
		}
	}
	return false
}

type readyWriter struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	once  sync.Once
	ready chan struct{}
}

func (w *readyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.buf.Write(p)
	w.mu.Unlock()
	w.once.Do(func() { close(w.ready) })
	return n, err
}

func (w *readyWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestGuardRejectsCrossSiteRebindingAndNonJSON(t *testing.T) {
	f := newFixture(t, true)
	h := newHandler(t, f)
	post := func(mutate func(r *http.Request)) int {
		req := httptest.NewRequest(http.MethodPost, "/api/chat/reset", strings.NewReader(`{"bot":"personales/familia"}`))
		req.Host = "127.0.0.1:7788"
		req.Header.Set("Content-Type", "application/json")
		mutate(req)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	cases := []struct {
		name   string
		mutate func(r *http.Request)
		want   int
	}{
		{"foreign host", func(r *http.Request) { r.Host = "evil.example:7788" }, http.StatusForbidden},
		{"cross origin", func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden},
		{"cross-site fetch", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		{"text/plain body", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusBadRequest},
		{"same-origin JSON", func(r *http.Request) {}, http.StatusOK},
	}
	for _, tc := range cases {
		if got := post(tc.mutate); got != tc.want {
			t.Fatalf("%s: status = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestProjectAddRejectsMissingRepo(t *testing.T) {
	f := newFixture(t, true)
	h := newHandler(t, f)
	body := callJSON(t, h, http.MethodPost, "/api/projects", map[string]any{"bot": "trabajo/OTRO", "kind": "existing", "repo": "  "}, http.StatusBadRequest)
	if !strings.Contains(string(body), "repo is required") {
		t.Fatalf("missing repo error = %s", body)
	}
}

func TestServeRejectsNonLoopbackAddress(t *testing.T) {
	f := newFixture(t, true)
	err := web.Serve(context.Background(), f.deps(), "0.0.0.0:0", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("Serve(0.0.0.0) error = %v, want loopback error", err)
	}
}

func TestArmRejectsUnknownJSONFields(t *testing.T) {
	f := newFixture(t, true)
	f.runner.armOutput = "should not run"
	h := newHandler(t, f)
	body := callJSON(t, h, http.MethodPost, "/api/arm", map[string]any{"bot": "trabajo/DUCE/BE", "worktrees": 1, "dry": true}, http.StatusBadRequest)
	if !strings.Contains(string(body), "invalid JSON body") {
		t.Fatalf("unknown field error = %s", body)
	}
}

func TestMessageSendDoesNotBlockLogReads(t *testing.T) {
	f := newFixture(t, true)
	f.runner.hold = make(chan struct{})
	f.runner.started = make(chan struct{})
	h := newHandler(t, f)
	sent := make(chan int, 1)
	go func() {
		sent <- perform(t, h, http.MethodPost, "/api/messages", []byte(`{"from":"personales/familia","to":"personales/familia","message":"hola"}`)).Code
	}()
	select {
	case <-f.runner.started:
	case <-time.After(2 * time.Second):
		t.Fatal("delivery did not start")
	}
	read := make(chan int, 1)
	go func() {
		read <- perform(t, h, http.MethodGet, "/api/overview", nil).Code
	}()
	select {
	case code := <-read:
		if code != http.StatusOK {
			t.Fatalf("overview during send: status = %d", code)
		}
	case <-time.After(2 * time.Second):
		close(f.runner.hold)
		t.Fatal("overview blocked while a message delivery was in flight")
	}
	close(f.runner.hold)
	select {
	case code := <-sent:
		if code != http.StatusOK {
			t.Fatalf("send status = %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("send did not finish after releasing the provider")
	}
}

func TestServePrintsURLAndShutsDownOnCancel(t *testing.T) {
	f := newFixture(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	out := &readyWriter{ready: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- web.Serve(ctx, f.deps(), "127.0.0.1:0", out) }()
	select {
	case <-out.ready:
	case err := <-done:
		t.Fatalf("Serve exited before printing: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not print its URL")
	}
	url := strings.TrimSpace(out.String())
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get(url)
	if err != nil {
		cancel()
		t.Fatalf("GET printed URL: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("GET printed URL status = %d", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve after cancel: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("Serve did not stop after cancellation")
	}
}
