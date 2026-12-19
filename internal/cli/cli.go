// Package cli implements the mob command line.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mob/internal/bot"
	"mob/internal/process"
)

// errUsage marks invocation errors that exit with status 2.
var errUsage = errors.New("usage error")

// App holds the CLI's external dependencies so commands stay testable.
type App struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	Runner process.Runner
}

type command struct {
	usage string
	run   func(ctx context.Context, a *App, args []string) error
}

// commands is the registry of subcommands; each owns its flags.
var commands = map[string]command{
	"tree":    {"tree [--root dir]                         list every bot", runTree},
	"resolve": {"resolve <bot> [--json] [--no-global]       show a bot's context, skills and MCP", runResolve},
	"chat":    {"chat <bot> [message] [--provider p] [--model m] [--no-global]\n                                            talk to a bot (REPL without message)", runChat},
	"send":    {"send <from> <to> <message> [--intent i] [--trace id]\n                                            message another bot and print its reply", runSend},
	"log":     {"log [--trace id] [--bot path] [--json]     show the bot message trace (.mob/bus.jsonl)", runLog},
	"project": {"project add <trabajo/bot> (--existing <repo> | --greenfield <repo>) [--key k] [--base b] [--workers dev,qa,tst]\n" +
		"  project list | flow <bot> | arm <bot> [--worktrees n] [--branch b] [--dry-run]\n" +
		"                                            manage work projects and their herdr-flow team", runProject},
	"ui":  {"ui [--root dir]                           open the terminal UI", runUI},
	"web": {"web [--root dir] [--addr host:port]       serve the local web UI", runWeb},
}

func usage() string {
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("usage: mob <command> [flags]\n\nCommands:\n")
	for _, n := range names {
		fmt.Fprintf(&b, "  %s\n", commands[n].usage)
	}
	b.WriteString(`
Common flags:
  --root <dir>    project root (default: $MOB_ROOT or current directory)

Environment:
  MOB_ROOT        project root
  MOB_GLOBAL_DIR  global scope directory (default: ~/.config/mob)
`)
	return b.String()
}

// Run executes the CLI and returns the process exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	err := a.dispatch(ctx, args)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		fmt.Fprintf(a.Stderr, "mob: %v\n\n%s", err, usage())
		return 2
	default:
		fmt.Fprintf(a.Stderr, "mob: %v\n", err)
		return 1
	}
}

func (a *App) dispatch(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: missing command", errUsage)
	}
	cmd, ok := commands[args[0]]
	if !ok {
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
	return cmd.run(ctx, a, args[1:])
}

// flagSet is a FlagSet with the common --root flag.
type flagSet struct {
	*flag.FlagSet
	root string
}

func newFlags(name string) *flagSet {
	f := &flagSet{FlagSet: flag.NewFlagSet(name, flag.ContinueOnError)}
	f.SetOutput(io.Discard)
	f.StringVar(&f.root, "root", "", "")
	return f
}

// parse accepts flags before and after positional arguments and returns
// the positionals.
func (f *flagSet) parse(args []string) ([]string, error) {
	var pos []string
	for {
		if err := f.Parse(args); err != nil {
			return nil, fmt.Errorf("%w: %v", errUsage, err)
		}
		if f.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, f.Arg(0))
		args = f.Args()[1:]
	}
}

func (a *App) projectRoot(f *flagSet) string {
	if f.root != "" {
		return f.root
	}
	if r := a.Getenv("MOB_ROOT"); r != "" {
		return r
	}
	return "."
}

// resolver scans the project and loads the global scope.
func (a *App) resolver(f *flagSet) (*bot.Resolver, error) {
	tree, err := bot.Scan(os.DirFS(a.projectRoot(f)))
	if err != nil {
		return nil, err
	}
	global, err := bot.LoadGlobal(a.globalFS())
	if err != nil {
		return nil, err
	}
	return bot.NewResolver(tree, global)
}

// globalFS returns the global scope directory, or nil when it does not exist.
func (a *App) globalFS() fs.FS {
	dir := a.Getenv("MOB_GLOBAL_DIR")
	if dir == "" {
		cfg, err := os.UserConfigDir()
		if err != nil {
			return nil
		}
		dir = filepath.Join(cfg, "mob")
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil
	}
	return os.DirFS(dir)
}

func botPath(p string) string { return filepath.ToSlash(filepath.Clean(p)) }
