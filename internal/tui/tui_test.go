package tui_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"mob/internal/bot"
	"mob/internal/bus"
	"mob/internal/project"
	"mob/internal/tui"
)

type fakeChat struct {
	got    []string
	answer string
	err    error
}

func (c *fakeChat) Send(_ context.Context, msg string) (string, error) {
	c.got = append(c.got, msg)
	return c.answer, c.err
}

type fakeBackend struct {
	botsErr error
	chat    *fakeChat
	armed   []bool // dryRun flag of each Arm call
}

func (b *fakeBackend) Bots() ([]string, error) {
	return []string{"personales/familia", "trabajo/DUCE/BE"}, b.botsErr
}

func (b *fakeBackend) Details(path string) (tui.Details, error) {
	d := tui.Details{Resolution: bot.Resolution{
		Bot: path, Provider: "claude",
		Context: []bot.ContextLayer{{Source: path, Content: "ctx"}},
		Skills:  []bot.Skill{{Name: "skill-of-" + path, Source: bot.SourceLocal}},
	}}
	if path == "trabajo/DUCE/BE" {
		d.Project = &project.Project{Bot: path, Config: project.Config{
			Kind: project.Existing, Repo: "/repos/Fixy-BE", FlowKey: "fixy-be", BaseBranch: "main",
			Workers: []string{"dev", "qa", "tst"},
		}}
	}
	return d, nil
}

func (b *fakeBackend) NewChat(string) (tui.Chat, error) { return b.chat, nil }

func (b *fakeBackend) Log(path string) ([]bus.Envelope, error) {
	return []bus.Envelope{{From: path, To: "x", Status: bus.StatusDelivered, Payload: "logged-msg"}}, nil
}

func (b *fakeBackend) Arm(_ context.Context, _ string, dryRun bool) (string, error) {
	b.armed = append(b.armed, dryRun)
	if dryRun {
		return "PLAN: arm fixy-be", nil
	}
	return "ARMED", nil
}

func key(s string) tea.Msg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// press sends msgs and runs every returned command (except quit) synchronously,
// feeding its message back, like the Bubbletea runtime would.
func press(t *testing.T, m tea.Model, msgs ...tea.Msg) tea.Model {
	t.Helper()
	for _, msg := range msgs {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		for cmd != nil {
			out := cmd()
			if _, quit := out.(tea.QuitMsg); quit || out == nil {
				break
			}
			m, cmd = m.Update(out)
		}
	}
	return m
}

func start(t *testing.T, b *fakeBackend) tea.Model {
	t.Helper()
	m := tui.New(context.Background(), b)
	return press(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
}

func TestBrowseShowsTreeAndSelectedDetails(t *testing.T) {
	m := start(t, &fakeBackend{})
	v := m.View()
	for _, want := range []string{"personales/familia", "trabajo/DUCE/BE", "skill-of-personales/familia", "claude"} {
		if !strings.Contains(v, want) {
			t.Errorf("view missing %q:\n%s", want, v)
		}
	}
	m = press(t, m, key("down"))
	if v := m.View(); !strings.Contains(v, "skill-of-trabajo/DUCE/BE") {
		t.Errorf("details did not follow selection:\n%s", v)
	}
}

func TestProjectShowsTeam(t *testing.T) {
	m := press(t, start(t, &fakeBackend{}), key("down"))
	v := m.View()
	for _, want := range []string{"dev", "worker", "fixy-be-1", "qa", "gate", "fixy-be-qa", "fixy-be-tst", "/repos/Fixy-BE"} {
		if !strings.Contains(v, want) {
			t.Errorf("team panel missing %q:\n%s", want, v)
		}
	}
}

func TestChatSendsAndRendersReply(t *testing.T) {
	c := &fakeChat{answer: "hola humano"}
	m := press(t, start(t, &fakeBackend{chat: c}), key("enter"), key("hola"), key("enter"))
	if len(c.got) != 1 || c.got[0] != "hola" {
		t.Fatalf("sent = %v", c.got)
	}
	v := m.View()
	if !strings.Contains(v, "hola humano") || !strings.Contains(v, "hola") {
		t.Errorf("chat view:\n%s", v)
	}
	m = press(t, m, key("esc"))
	if !strings.Contains(m.View(), "skill-of-personales/familia") {
		t.Error("esc should return to browse")
	}
}

func TestChatErrorIsShown(t *testing.T) {
	c := &fakeChat{err: errors.New("not logged in")}
	m := press(t, start(t, &fakeBackend{chat: c}), key("enter"), key("x"), key("enter"))
	if !strings.Contains(m.View(), "not logged in") {
		t.Errorf("error not shown:\n%s", m.View())
	}
}

func TestLogView(t *testing.T) {
	m := press(t, start(t, &fakeBackend{}), key("l"))
	if !strings.Contains(m.View(), "logged-msg") {
		t.Errorf("log view:\n%s", m.View())
	}
}

func TestArmRequiresDryRunThenConfirmation(t *testing.T) {
	b := &fakeBackend{}
	m := press(t, start(t, b), key("down"), key("a"))
	if len(b.armed) != 1 || !b.armed[0] || !strings.Contains(m.View(), "PLAN: arm fixy-be") {
		t.Fatalf("first step must be a dry-run: armed=%v\n%s", b.armed, m.View())
	}
	press(t, m, key("n"))
	if len(b.armed) != 1 {
		t.Fatalf("cancel must not arm: %v", b.armed)
	}
	m = press(t, m, key("a"), key("y"))
	if len(b.armed) != 3 || b.armed[2] || !strings.Contains(m.View(), "ARMED") {
		t.Fatalf("confirm must arm for real: armed=%v\n%s", b.armed, m.View())
	}
}

func TestArmIgnoredForNonProject(t *testing.T) {
	b := &fakeBackend{}
	press(t, start(t, b), key("a"))
	if len(b.armed) != 0 {
		t.Fatalf("armed a non-project bot: %v", b.armed)
	}
}

func TestQuit(t *testing.T) {
	_, cmd := start(t, &fakeBackend{}).Update(key("q"))
	if cmd == nil {
		t.Fatal("q must return a command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q must quit")
	}
}

func TestBackendErrorIsShown(t *testing.T) {
	m := start(t, &fakeBackend{botsErr: errors.New("bad mob.toml")})
	if !strings.Contains(m.View(), "bad mob.toml") {
		t.Errorf("view:\n%s", m.View())
	}
}
