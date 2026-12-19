package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"mob/internal/bot"
)

func runTree(_ context.Context, a *App, args []string) error {
	f := newFlags("tree")
	if _, err := f.parse(args); err != nil {
		return err
	}
	tree, err := bot.Scan(os.DirFS(a.projectRoot(f)))
	if err != nil {
		return err
	}
	for _, n := range tree.Nodes() {
		depth := strings.Count(n.Path, "/")
		fmt.Fprintf(a.Stdout, "%s%s  (%d skills)\n", strings.Repeat("  ", depth), n.Path, len(n.Skills))
	}
	return nil
}

func runResolve(_ context.Context, a *App, args []string) error {
	f := newFlags("resolve")
	noGlobal := f.Bool("no-global", false, "")
	asJSON := f.Bool("json", false, "")
	pos, err := f.parse(args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("%w: resolve needs exactly one bot path", errUsage)
	}
	r, err := a.resolver(f)
	if err != nil {
		return err
	}
	res, err := r.Resolve(botPath(pos[0]), bot.Options{DisableGlobal: *noGlobal})
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	printResolution(a.Stdout, res)
	return nil
}

func printResolution(w io.Writer, res bot.Resolution) {
	fmt.Fprintf(w, "Bot: %s (%s) · global: %t", res.Bot, res.Family, res.InheritGlobal)
	if res.Provider != "" {
		fmt.Fprintf(w, " · provider: %s", res.Provider)
	}
	if res.Model != "" {
		fmt.Fprintf(w, " · model: %s", res.Model)
	}
	fmt.Fprint(w, "\n\nContext\n")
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
