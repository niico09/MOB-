package cli

import (
	"bufio"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"mob/internal/bot"
	"mob/internal/chat"
	"mob/internal/provider"
)

const exitCommand = "/exit"

func runChat(ctx context.Context, a *App, args []string) error {
	f := newFlags("chat")
	providerName := f.String("provider", "", "")
	model := f.String("model", "", "")
	noGlobal := f.Bool("no-global", false, "")
	pos, err := f.parse(args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("%w: chat needs a bot path", errUsage)
	}
	session, err := a.newSession(f, botPath(pos[0]), *providerName, *model, *noGlobal)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		answer, err := session.Send(ctx, strings.Join(pos[1:], " "))
		if err != nil {
			return err
		}
		fmt.Fprintln(a.Stdout, answer)
		return nil
	}
	return a.repl(ctx, session)
}

// newSession resolves the bot and picks the provider: flag, then the bot's
// mob.toml, then provider.Default. The model follows the same order.
func (a *App) newSession(f *flagSet, path, providerFlag, modelFlag string, noGlobal bool) (*chat.Session, error) {
	r, err := a.resolver(f)
	if err != nil {
		return nil, err
	}
	res, err := r.Resolve(path, bot.Options{DisableGlobal: noGlobal})
	if err != nil {
		return nil, err
	}
	return a.sessionFor(f, res, providerFlag, modelFlag)
}

// sessionFor builds a chat session for an already resolved bot.
func (a *App) sessionFor(f *flagSet, res bot.Resolution, providerFlag, modelFlag string) (*chat.Session, error) {
	p, err := provider.New(firstNonEmpty(providerFlag, res.Provider, provider.Default), a.Runner)
	if err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(a.projectRoot(f))
	if err != nil {
		return nil, err
	}
	return chat.NewSession(p, res, chat.Options{Model: firstNonEmpty(modelFlag, res.Model), Dir: dir})
}

// repl reads one message per line until EOF or /exit. A failed turn is
// reported and the conversation continues.
func (a *App) repl(ctx context.Context, s *chat.Session) error {
	in := bufio.NewScanner(a.Stdin)
	in.Buffer(make([]byte, 64*1024), 1024*1024)
	fmt.Fprintf(a.Stderr, "Type %s or Ctrl-D to quit.\n", exitCommand)
	for {
		fmt.Fprint(a.Stderr, "> ")
		if !in.Scan() {
			return in.Err()
		}
		msg := strings.TrimSpace(in.Text())
		switch {
		case msg == "":
			continue
		case msg == exitCommand:
			return nil
		}
		answer, err := s.Send(ctx, msg)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			fmt.Fprintf(a.Stderr, "mob: %v\n", err)
			continue
		}
		fmt.Fprintln(a.Stdout, answer)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
