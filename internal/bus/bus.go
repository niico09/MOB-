// Package bus routes messages between bots, enforces cross-family
// permissions and records every message in an append-only trace log.
package bus

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"mob/internal/bot"
)

// ErrDenied is returned when the receiver does not accept the sender.
var ErrDenied = errors.New("message denied")

// Status values recorded in the log.
const (
	StatusDelivered = "delivered"
	StatusDenied    = "denied"
	StatusFailed    = "failed"
	StatusReply     = "reply"
)

// DefaultIntent is used when a message does not set one.
const DefaultIntent = "ask"

// Envelope is one logged message.
type Envelope struct {
	ID      string    `json:"id"`
	TraceID string    `json:"trace_id"`
	ReplyTo string    `json:"reply_to,omitempty"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Intent  string    `json:"intent"`
	Payload string    `json:"payload"`
	Status  string    `json:"status"`
	Error   string    `json:"error,omitempty"`
	Time    time.Time `json:"time"`
}

// Message is what a caller sends; the bus turns it into an Envelope.
type Message struct {
	From, To, Intent, Payload, TraceID string
}

// Directory resolves bot paths.
type Directory interface {
	Resolve(path string) (bot.Resolution, error)
}

// Deliverer makes the receiving bot answer a message.
type Deliverer interface {
	Deliver(ctx context.Context, e Envelope) (string, error)
}

// Log persists envelopes.
type Log interface {
	Append(e Envelope) error
}

// Deps are the Bus collaborators. Now and NewID are optional.
type Deps struct {
	Directory Directory
	Deliverer Deliverer
	Log       Log
	Now       func() time.Time
	NewID     func() string
}

// Bus sends messages between bots.
type Bus struct{ d Deps }

// New validates deps and returns a Bus.
func New(d Deps) (*Bus, error) {
	if d.Directory == nil || d.Deliverer == nil || d.Log == nil {
		return nil, errors.New("new bus: directory, deliverer and log are required")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.NewID == nil {
		d.NewID = randomID
	}
	return &Bus{d: d}, nil
}

// Send delivers m and returns the receiver's reply. Every outcome that
// passed validation (delivered, denied, failed) is logged.
func (b *Bus) Send(ctx context.Context, m Message) (Envelope, error) {
	if strings.TrimSpace(m.Payload) == "" {
		return Envelope{}, errors.New("send: empty payload")
	}
	from, err := b.d.Directory.Resolve(m.From)
	if err != nil {
		return Envelope{}, fmt.Errorf("send: sender: %w", err)
	}
	to, err := b.d.Directory.Resolve(m.To)
	if err != nil {
		return Envelope{}, fmt.Errorf("send: receiver: %w", err)
	}

	req := b.envelope(from.Bot, to.Bot, m)
	if !Allowed(from, to) {
		req.Status = StatusDenied
		if err := b.d.Log.Append(req); err != nil {
			return Envelope{}, err
		}
		return Envelope{}, fmt.Errorf("%w: %s -> %s (add allow_from to %s's mob.toml)", ErrDenied, from.Bot, to.Bot, to.Bot)
	}

	answer, derr := b.d.Deliverer.Deliver(ctx, req)
	if derr != nil {
		req.Status, req.Error = StatusFailed, derr.Error()
		if err := b.d.Log.Append(req); err != nil {
			return Envelope{}, errors.Join(derr, err)
		}
		return Envelope{}, fmt.Errorf("send: deliver to %s: %w", to.Bot, derr)
	}
	req.Status = StatusDelivered
	if err := b.d.Log.Append(req); err != nil {
		return Envelope{}, err
	}

	reply := Envelope{
		ID: b.d.NewID(), TraceID: req.TraceID, ReplyTo: req.ID,
		From: to.Bot, To: from.Bot, Intent: StatusReply, Payload: answer,
		Status: StatusReply, Time: b.d.Now().UTC(),
	}
	if err := b.d.Log.Append(reply); err != nil {
		return Envelope{}, err
	}
	return reply, nil
}

func (b *Bus) envelope(from, to string, m Message) Envelope {
	intent := m.Intent
	if intent == "" {
		intent = DefaultIntent
	}
	trace := m.TraceID
	if trace == "" {
		trace = b.d.NewID()
	}
	return Envelope{
		ID: b.d.NewID(), TraceID: trace, From: from, To: to,
		Intent: intent, Payload: m.Payload, Time: b.d.Now().UTC(),
	}
}

// Allowed reports whether from may message to: always within a family;
// across families only when a receiver allow_from rule matches the sender
// path or one of its ancestors, or is "*".
func Allowed(from, to bot.Resolution) bool {
	if from.Family == to.Family {
		return true
	}
	for _, p := range to.AllowFrom {
		if p == "*" || from.Bot == p || strings.HasPrefix(from.Bot, p+"/") {
			return true
		}
	}
	return false
}

func randomID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("bus: random id: %v", err)) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b[:])
}
