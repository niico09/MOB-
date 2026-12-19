// Package chat turns a resolved bot into a conversation with a provider.
package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"mob/internal/bot"
	"mob/internal/provider"
)

// SystemPrompt renders a bot's identity, context layers (general to
// specific) and skill index. Skill paths are relative to the project root,
// which is the provider's working directory.
func SystemPrompt(res bot.Resolution) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are the MOB bot %q (family: %s).\n", res.Bot, res.Family)
	if len(res.Context) > 0 {
		b.WriteString("\n# Context\n")
		for _, l := range res.Context {
			fmt.Fprintf(&b, "\n## %s\n%s\n", l.Source, strings.TrimSpace(l.Content))
		}
	}
	if len(res.Skills) > 0 {
		b.WriteString("\n# Skills\nRead a skill file before applying it. Paths are relative to the working directory.\n")
		for _, s := range res.Skills {
			fmt.Fprintf(&b, "- %s (%s): %s\n", s.Name, s.Source, s.Path)
		}
	}
	return b.String()
}

// Options configure a Session.
type Options struct {
	Model string
	Dir   string
}

type turn struct{ user, assistant string }

// Session is a stateless-provider conversation: the transcript travels in
// every prompt, so it works the same with any CLI.
type Session struct {
	provider provider.Provider
	system   string
	opts     Options
	history  []turn
}

// NewSession prepares a conversation with the bot described by res.
func NewSession(p provider.Provider, res bot.Resolution, opts Options) (*Session, error) {
	if p == nil {
		return nil, errors.New("new session: provider is nil")
	}
	return &Session{provider: p, system: SystemPrompt(res), opts: opts}, nil
}

// Send asks one question; only successful turns enter the history.
func (s *Session) Send(ctx context.Context, msg string) (string, error) {
	answer, err := s.provider.Ask(ctx, provider.Request{
		System: s.system,
		Prompt: s.prompt(msg),
		Model:  s.opts.Model,
		Dir:    s.opts.Dir,
	})
	if err != nil {
		return "", err
	}
	s.history = append(s.history, turn{user: msg, assistant: answer})
	return answer, nil
}

func (s *Session) prompt(msg string) string {
	if len(s.history) == 0 {
		return msg
	}
	var b strings.Builder
	b.WriteString("Conversation so far:\n\n")
	for _, t := range s.history {
		fmt.Fprintf(&b, "User: %s\nAssistant: %s\n\n", t.user, t.assistant)
	}
	fmt.Fprintf(&b, "User: %s", msg)
	return b.String()
}
