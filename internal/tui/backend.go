// Package tui is MOB's terminal UI: browse bots, inspect their context and
// project team, chat with them, read their message log and arm herdr-flow.
package tui

import (
	"context"

	"mob/internal/bot"
	"mob/internal/bus"
	"mob/internal/project"
)

// Details is everything the UI shows about one bot.
type Details struct {
	Resolution bot.Resolution
	Project    *project.Project // nil when the bot is not a work project
}

// Chat is a conversation with one bot.
type Chat interface {
	Send(ctx context.Context, msg string) (string, error)
}

// Backend is what the UI needs from MOB. The CLI provides the real one.
type Backend interface {
	Bots() ([]string, error)
	Details(path string) (Details, error)
	NewChat(path string) (Chat, error)
	Log(path string) ([]bus.Envelope, error)
	// Arm runs herdr-flow for the project bot; dryRun only prints the plan.
	Arm(ctx context.Context, path string, dryRun bool) (string, error)
}
