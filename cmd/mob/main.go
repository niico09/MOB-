// Command mob runs the MOB (My Own Bots) CLI.
package main

import (
	"context"
	"os"
	"os/signal"

	"mob/internal/cli"
	"mob/internal/process"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	app := &cli.App{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Getenv: os.Getenv,
		Runner: process.ExecRunner{},
	}
	code := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
