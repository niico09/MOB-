package chat_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mob/internal/bot"
	"mob/internal/chat"
	"mob/internal/provider"
)

type fakeProvider struct {
	reqs   []provider.Request
	answer string
	err    error
}

func (f *fakeProvider) Ask(_ context.Context, r provider.Request) (string, error) {
	f.reqs = append(f.reqs, r)
	return f.answer, f.err
}

func resolution() bot.Resolution {
	return bot.Resolution{
		Bot:    "personales/familia/ingresos",
		Family: bot.Personal,
		Context: []bot.ContextLayer{
			{Source: "global", Content: "global prefs"},
			{Source: "personales/familia", Content: "members: 4"},
		},
		Skills: []bot.Skill{{Name: "tracking", Path: "personales/familia/ingresos/tracking/skill.md", Source: bot.SourceLocal}},
	}
}

func TestSystemPromptIncludesIdentityContextInOrderAndSkills(t *testing.T) {
	sys := chat.SystemPrompt(resolution())
	for _, want := range []string{
		`MOB bot "personales/familia/ingresos"`,
		"## global\nglobal prefs",
		"## personales/familia\nmembers: 4",
		"- tracking (local): personales/familia/ingresos/tracking/skill.md",
	} {
		if !strings.Contains(sys, want) {
			t.Errorf("system prompt missing %q:\n%s", want, sys)
		}
	}
	if strings.Index(sys, "global prefs") > strings.Index(sys, "members: 4") {
		t.Error("context must be ordered general to specific")
	}
}

func TestSessionCarriesHistory(t *testing.T) {
	p := &fakeProvider{answer: "A1"}
	s, err := chat.NewSession(p, resolution(), chat.Options{Model: "m", Dir: "/proj"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	p.answer = "A2"
	got, err := s.Send(context.Background(), "second")
	if err != nil || got != "A2" {
		t.Fatalf("got %q, %v", got, err)
	}
	first, second := p.reqs[0], p.reqs[1]
	if first.Prompt != "first" || first.Model != "m" || first.Dir != "/proj" || first.System == "" {
		t.Fatalf("first request = %+v", first)
	}
	for _, want := range []string{"User: first", "Assistant: A1", "User: second"} {
		if !strings.Contains(second.Prompt, want) {
			t.Errorf("second prompt missing %q:\n%s", want, second.Prompt)
		}
	}
}

func TestFailedTurnIsNotRecorded(t *testing.T) {
	p := &fakeProvider{err: errors.New("down")}
	s, _ := chat.NewSession(p, resolution(), chat.Options{})
	if _, err := s.Send(context.Background(), "lost"); err == nil {
		t.Fatal("expected error")
	}
	p.err, p.answer = nil, "ok"
	if _, err := s.Send(context.Background(), "again"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.reqs[1].Prompt, "lost") {
		t.Errorf("failed turn leaked into history: %q", p.reqs[1].Prompt)
	}
}

func TestNewSessionRequiresProvider(t *testing.T) {
	if _, err := chat.NewSession(nil, resolution(), chat.Options{}); err == nil {
		t.Fatal("expected error")
	}
}
