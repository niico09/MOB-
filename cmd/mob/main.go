// Command mob runs the MOB (My Own Bots) CLI.
package main

import (
	"os"

	"mob/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}
