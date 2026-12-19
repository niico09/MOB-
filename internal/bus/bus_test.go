package bus_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"mob/internal/bot"
	"mob/internal/bus"
)

type fakeDeliverer struct {
	got    []bus.Envelope
	answer string
	err    error
}

func (f *fakeDeliverer) Deliver(_ context.Context, e bus.Envelope) (string, error) {
	f.got = append(f.got, e)
	return f.answer, f.err
}

type fakeDirectory map[string]bot.Resolution

func (d fakeDirectory) Resolve(p string) (bot.Resolution, error) {
	r, ok := d[p]
	if !ok {
		return bot.Resolution{}, fmt.Errorf("%w: %s", bot.ErrBotNotFound, p)
	}
	return r, nil
}

func directory() fakeDirectory {
	return fakeDirectory{
		"personales/familia":          {Bot: "personales/familia", Family: bot.Personal},
		"personales/familia/ingresos": {Bot: "personales/familia/ingresos", Family: bot.Personal},
		"trabajo/DUCE/BE":             {Bot: "trabajo/DUCE/BE", Family: bot.Work},
		"trabajo/DUCE/FE":             {Bot: "trabajo/DUCE/FE", Family: bot.Work, AllowFrom: []string{"personales/familia"}},
		"trabajo/CLANK":               {Bot: "trabajo/CLANK", Family: bot.Work, AllowFrom: []string{"*"}},
	}
}

type fixture struct {
	bus       *bus.Bus
	log       *bus.JSONLLog
	deliverer *fakeDeliverer
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	log := bus.NewJSONLLog(filepath.Join(t.TempDir(), ".mob", "bus.jsonl"))
	d := &fakeDeliverer{answer: "pong"}
	n := 0
	b, err := bus.New(bus.Deps{
		Directory: directory(),
		Deliverer: d,
		Log:       log,
		Now:       func() time.Time { return time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC) },
		NewID:     func() string { n++; return fmt.Sprintf("id%d", n) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return fixture{bus: b, log: log, deliverer: d}
}

func readAll(t *testing.T, log *bus.JSONLLog) []bus.Envelope {
	t.Helper()
	es, err := log.Read(bus.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func TestSameFamilyDeliversAndLogsRequestAndReply(t *testing.T) {
	f := newFixture(t)
	reply, err := f.bus.Send(context.Background(), bus.Message{
		From: "personales/familia/ingresos", To: "personales/familia", Intent: "ask", Payload: "ping",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reply.Payload != "pong" || reply.From != "personales/familia" || reply.To != "personales/familia/ingresos" {
		t.Fatalf("reply = %+v", reply)
	}
	if got := f.deliverer.got[0]; got.Payload != "ping" || got.Intent != "ask" || got.TraceID == "" {
		t.Fatalf("delivered = %+v", got)
	}
	es := readAll(t, f.log)
	if len(es) != 2 {
		t.Fatalf("log = %+v", es)
	}
	req, rep := es[0], es[1]
	if req.Status != bus.StatusDelivered || rep.Status != bus.StatusReply {
		t.Errorf("statuses = %q, %q", req.Status, rep.Status)
	}
	if rep.ReplyTo != req.ID || rep.TraceID != req.TraceID {
		t.Errorf("reply not linked: req=%+v rep=%+v", req, rep)
	}
}

func TestCrossFamilyDeniedByDefaultAndLogged(t *testing.T) {
	f := newFixture(t)
	_, err := f.bus.Send(context.Background(), bus.Message{From: "personales/familia", To: "trabajo/DUCE/BE", Payload: "hi"})
	if !errors.Is(err, bus.ErrDenied) {
		t.Fatalf("err = %v, want ErrDenied", err)
	}
	if len(f.deliverer.got) != 0 {
		t.Fatal("denied message was delivered")
	}
	es := readAll(t, f.log)
	if len(es) != 1 || es[0].Status != bus.StatusDenied {
		t.Fatalf("log = %+v", es)
	}
}

func TestCrossFamilyAllowedByReceiverRule(t *testing.T) {
	cases := []struct{ from, to string }{
		{"personales/familia", "trabajo/DUCE/FE"},          // exact
		{"personales/familia/ingresos", "trabajo/DUCE/FE"}, // descendant of allowed prefix
		{"personales/familia", "trabajo/CLANK"},            // wildcard
	}
	for _, c := range cases {
		f := newFixture(t)
		if _, err := f.bus.Send(context.Background(), bus.Message{From: c.from, To: c.to, Payload: "x"}); err != nil {
			t.Errorf("%s -> %s: %v", c.from, c.to, err)
		}
	}
	// Rules are directional: FE allowing familia does not let FE reach familia.
	f := newFixture(t)
	if _, err := f.bus.Send(context.Background(), bus.Message{From: "trabajo/DUCE/FE", To: "personales/familia", Payload: "x"}); !errors.Is(err, bus.ErrDenied) {
		t.Errorf("reverse direction: err = %v, want ErrDenied", err)
	}
}

func TestDeliveryFailureIsLogged(t *testing.T) {
	f := newFixture(t)
	f.deliverer.err = errors.New("cli down")
	_, err := f.bus.Send(context.Background(), bus.Message{From: "trabajo/DUCE/BE", To: "trabajo/DUCE/FE", Payload: "x"})
	if err == nil {
		t.Fatal("expected error")
	}
	es := readAll(t, f.log)
	if len(es) != 1 || es[0].Status != bus.StatusFailed || es[0].Error != "cli down" {
		t.Fatalf("log = %+v", es)
	}
}

func TestTraceIDIsPropagated(t *testing.T) {
	f := newFixture(t)
	reply, err := f.bus.Send(context.Background(), bus.Message{From: "trabajo/DUCE/BE", To: "trabajo/DUCE/FE", Payload: "x", TraceID: "t-1"})
	if err != nil {
		t.Fatal(err)
	}
	if reply.TraceID != "t-1" || f.deliverer.got[0].TraceID != "t-1" {
		t.Fatalf("trace not propagated: %+v", reply)
	}
}

func TestSendValidatesInput(t *testing.T) {
	f := newFixture(t)
	for _, m := range []bus.Message{
		{From: "trabajo/DUCE/BE", To: "trabajo/DUCE/FE", Payload: "  "},
		{From: "trabajo/NOPE", To: "trabajo/DUCE/FE", Payload: "x"},
		{From: "trabajo/DUCE/BE", To: "trabajo/NOPE", Payload: "x"},
	} {
		if _, err := f.bus.Send(context.Background(), m); err == nil {
			t.Errorf("message %+v: expected error", m)
		}
	}
	if es := readAll(t, f.log); len(es) != 0 {
		t.Errorf("invalid messages must not be logged: %+v", es)
	}
}

func TestLogFilters(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.bus.Send(ctx, bus.Message{From: "trabajo/DUCE/BE", To: "trabajo/DUCE/FE", Payload: "a", TraceID: "t-a"})
	f.bus.Send(ctx, bus.Message{From: "personales/familia", To: "personales/familia/ingresos", Payload: "b", TraceID: "t-b"})

	byTrace, _ := f.log.Read(bus.Filter{TraceID: "t-b"})
	if len(byTrace) != 2 {
		t.Errorf("by trace = %d entries, want 2", len(byTrace))
	}
	byBot, _ := f.log.Read(bus.Filter{Bot: "trabajo/DUCE/FE"})
	if len(byBot) != 2 {
		t.Errorf("by bot = %d entries, want 2 (as receiver and as replier)", len(byBot))
	}
}

func TestReadMissingLogIsEmpty(t *testing.T) {
	es, err := bus.NewJSONLLog(filepath.Join(t.TempDir(), "none.jsonl")).Read(bus.Filter{})
	if err != nil || len(es) != 0 {
		t.Fatalf("es=%v err=%v", es, err)
	}
}
