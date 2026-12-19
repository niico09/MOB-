// Package cli implements the mob command line.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"mob/internal/bot"
)

const usage = `usage: mob <command> [flags]

Commands:
  tree                    list every bot in the project
  resolve <bot> [--json]  show a bot's effective context, skills and MCP

Flags:
  --root <dir>   project root (default: $MOB_ROOT or current directory)
  --no-global    (resolve) exclude global skills and preferences
  --json         (resolve) print JSON

Environment:
  MOB_ROOT        project root
  MOB_GLOBAL_DIR  global scope directory (default: ~/.config/mob)
`

// errUsage marks invocation errors that exit with status 2.
var errUsage = errors.New("usage error")

// Run executes the CLI and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	err := dispatch(args, stdout, getenv)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		fmt.Fprintf(stderr, "mob: %v\n\n%s", err, usage)
		return 2
	default:
		fmt.Fprintf(stderr, "mob: %v\n", err)
		return 1
	}
}

type flags struct {
	root     string
	noGlobal bool
	json     bool
	args     []string
}

// parseFlags accepts flags before and after positional arguments.
func parseFlags(name string, args []string) (flags, error) {
	var f flags
	fset := flag.NewFlagSet(name, flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	fset.StringVar(&f.root, "root", "", "")
	fset.BoolVar(&f.noGlobal, "no-global", false, "")
	fset.BoolVar(&f.json, "json", false, "")
	for {
		if err := fset.Parse(args); err != nil {
			return f, fmt.Errorf("%w: %v", errUsage, err)
		}
		if fset.NArg() == 0 {
			return f, nil
		}
		f.args = append(f.args, fset.Arg(0))
		args = fset.Args()[1:]
	}
}

func dispatch(args []string, stdout io.Writer, getenv func(string) string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: missing command", errUsage)
	}
	f, err := parseFlags(args[0], args[1:])
	if err != nil {
		return err
	}
	switch args[0] {
	case "tree":
		return runTree(f, stdout, getenv)
	case "resolve":
		return runResolve(f, stdout, getenv)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
}

func runTree(f flags, stdout io.Writer, getenv func(string) string) error {
	tree, err := bot.Scan(os.DirFS(projectRoot(f, getenv)))
	if err != nil {
		return err
	}
	for _, n := range tree.Nodes() {
		depth := strings.Count(n.Path, "/")
		fmt.Fprintf(stdout, "%s%s  (%d skills)\n", strings.Repeat("  ", depth), n.Path, len(n.Skills))
	}
	return nil
}

func runResolve(f flags, stdout io.Writer, getenv func(string) string) error {
	if len(f.args) != 1 {
		return fmt.Errorf("%w: resolve needs exactly one bot path", errUsage)
	}
	tree, err := bot.Scan(os.DirFS(projectRoot(f, getenv)))
	if err != nil {
		return err
	}
	global, err := bot.LoadGlobal(globalFS(getenv))
	if err != nil {
		return err
	}
	r, err := bot.NewResolver(tree, global)
	if err != nil {
		return err
	}
	res, err := r.Resolve(filepath.ToSlash(filepath.Clean(f.args[0])), bot.Options{DisableGlobal: f.noGlobal})
	if err != nil {
		return err
	}
	if f.json {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	printResolution(stdout, res)
	return nil
}

func printResolution(w io.Writer, res bot.Resolution) {
	fmt.Fprintf(w, "Bot: %s (%s) · global: %t\n\nContext\n", res.Bot, res.Family, res.InheritGlobal)
	for _, l := range res.Context {
		fmt.Fprintf(w, "  --- %s ---\n%s\n", l.Source, indent(l.Content))
	}
	fmt.Fprintln(w, "\nSkills")
	for _, s := range res.Skills {
		fmt.Fprintf(w, "  %-20s %-10s %s\n", s.Name, s.Source, s.Path)
	}
	fmt.Fprintln(w, "\nMCP")
	for _, m := range res.MCP {
		fmt.Fprintf(w, "  %-20s %s %s\n", m.Name, m.Command, strings.Join(m.Args, " "))
	}
}

func indent(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = "  " + l
	}
	return strings.Join(lines, "\n")
}

func projectRoot(f flags, getenv func(string) string) string {
	if f.root != "" {
		return f.root
	}
	if r := getenv("MOB_ROOT"); r != "" {
		return r
	}
	return "."
}

// globalFS returns the global scope directory, or nil when it does not exist.
func globalFS(getenv func(string) string) fs.FS {
	dir := getenv("MOB_GLOBAL_DIR")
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
