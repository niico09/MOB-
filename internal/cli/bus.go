package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"mob/internal/bot"
	"mob/internal/bus"
)

func runSend(ctx context.Context, a *App, args []string) error {
	f := newFlags("send")
	intent := f.String("intent", bus.DefaultIntent, "")
	trace := f.String("trace", "", "")
	pos, err := f.parse(args)
	if err != nil {
		return err
	}
	if len(pos) < 3 {
		return fmt.Errorf("%w: send needs <from> <to> <message>", errUsage)
	}
	r, err := a.resolver(f)
	if err != nil {
		return err
	}
	dir := resolverDirectory{r}
	b, err := bus.New(bus.Deps{
		Directory: dir,
		Deliverer: &chatDeliverer{app: a, flags: f, dir: dir},
		Log:       bus.NewJSONLLog(a.logPath(f)),
	})
	if err != nil {
		return err
	}
	reply, err := b.Send(ctx, bus.Message{
		From: botPath(pos[0]), To: botPath(pos[1]),
		Intent: *intent, Payload: strings.Join(pos[2:], " "), TraceID: *trace,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(a.Stdout, reply.Payload)
	fmt.Fprintf(a.Stderr, "trace: %s\n", reply.TraceID)
	return nil
}

func runLog(_ context.Context, a *App, args []string) error {
	f := newFlags("log")
	trace := f.String("trace", "", "")
	botFilter := f.String("bot", "", "")
	asJSON := f.Bool("json", false, "")
	if _, err := f.parse(args); err != nil {
		return err
	}
	filter := bus.Filter{TraceID: *trace}
	if *botFilter != "" {
		filter.Bot = botPath(*botFilter)
	}
	es, err := bus.NewJSONLLog(a.logPath(f)).Read(filter)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(a.Stdout)
		for _, e := range es {
			if err := enc.Encode(e); err != nil {
				return err
			}
		}
		return nil
	}
	for _, e := range es {
		fmt.Fprintf(a.Stdout, "%s  %-9s %s  %s -> %s  [%s] %s\n",
			e.Time.Format("2006-01-02 15:04:05"), e.Status, e.TraceID, e.From, e.To, e.Intent, oneLine(e.Payload, e.Error))
	}
	return nil
}

func (a *App) logPath(f *flagSet) string {
	return filepath.Join(a.projectRoot(f), filepath.FromSlash(bus.LogPath))
}

func oneLine(payload, errMsg string) string {
	s := payload
	if errMsg != "" {
		s += " (error: " + errMsg + ")"
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return s
}

// resolverDirectory adapts bot.Resolver to bus.Directory.
type resolverDirectory struct{ r *bot.Resolver }

func (d resolverDirectory) Resolve(p string) (bot.Resolution, error) {
	return d.r.Resolve(p, bot.Options{})
}

// chatDeliverer makes the receiving bot answer through its own provider.
type chatDeliverer struct {
	app   *App
	flags *flagSet
	dir   resolverDirectory
}

func (c *chatDeliverer) Deliver(ctx context.Context, e bus.Envelope) (string, error) {
	res, err := c.dir.Resolve(e.To)
	if err != nil {
		return "", err
	}
	s, err := c.app.sessionFor(c.flags, res, "", "")
	if err != nil {
		return "", err
	}
	return s.Send(ctx, fmt.Sprintf("Message from bot %q (intent: %s, trace: %s):\n\n%s", e.From, e.Intent, e.TraceID, e.Payload))
}
