package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"mob/internal/bot"
	"mob/internal/bus"
)

type resolverDirectory struct{ resolver *bot.Resolver }

func (d resolverDirectory) Resolve(path string) (bot.Resolution, error) {
	return d.resolver.Resolve(path, bot.Options{})
}

type chatDeliverer struct {
	server *server
	dir    resolverDirectory
}

func (d chatDeliverer) Deliver(ctx context.Context, envelope bus.Envelope) (string, error) {
	res, err := d.dir.Resolve(envelope.To)
	if err != nil {
		return "", err
	}
	session, err := d.server.newSession(res, "", "")
	if err != nil {
		return "", err
	}
	return session.Send(ctx, fmt.Sprintf("Message from bot %q (intent: %s, trace: %s):\n\n%s",
		envelope.From, envelope.Intent, envelope.TraceID, envelope.Payload))
}

func (s *server) handleMessages(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.handleMessageLog(w, r)
	case http.MethodPost:
		s.handleMessageSend(w, r)
	default:
		requireMethod(w, r, http.MethodGet)
	}
}

func (s *server) handleMessageLog(w http.ResponseWriter, r *http.Request) {
	filter := bus.Filter{TraceID: r.URL.Query().Get("trace")}
	if botPath := r.URL.Query().Get("bot"); botPath != "" {
		filter.Bot = cleanBotPath(botPath)
	}
	messages, err := s.log.Read(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if messages == nil {
		messages = []bus.Envelope{}
	}
	writeJSON(w, http.StatusOK, struct {
		Messages []bus.Envelope `json:"messages"`
	}{Messages: messages})
}

func (s *server) handleMessageSend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From    string `json:"from"`
		To      string `json:"to"`
		Message string `json:"message"`
		Intent  string `json:"intent"`
		Trace   string `json:"trace"`
	}
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		writeError(w, http.StatusBadRequest, "send: empty payload")
		return
	}
	resolver, err := s.resolver()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	from, to := cleanBotPath(req.From), cleanBotPath(req.To)
	for _, botPath := range []string{from, to} {
		if _, err := resolver.Resolve(botPath, bot.Options{}); err != nil {
			writeResolutionError(w, err)
			return
		}
	}
	trace := req.Trace
	if trace == "" {
		trace, err = newTraceID()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if req.Intent == "" {
		req.Intent = bus.DefaultIntent
	}
	dir := resolverDirectory{resolver: resolver}
	messageBus, err := bus.New(bus.Deps{
		Directory: dir, Deliverer: chatDeliverer{server: s, dir: dir}, Log: s.log,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Serialize sends so two deliveries never interleave; log reads keep
	// working while a send waits on the receiver's provider CLI. The pre-send
	// count also distinguishes a new failed or denied envelope from older
	// entries when callers reuse a trace ID.
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	before, err := s.log.Read(bus.Filter{TraceID: trace})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply, sendErr := messageBus.Send(r.Context(), bus.Message{
		From: from, To: to, Intent: req.Intent, Payload: req.Message, TraceID: trace,
	})
	messages, readErr := s.log.Read(bus.Filter{TraceID: trace})
	if readErr != nil {
		writeError(w, http.StatusInternalServerError, readErr.Error())
		return
	}
	if sendErr != nil {
		if errors.Is(sendErr, bot.ErrBotNotFound) {
			writeError(w, http.StatusNotFound, bot.ErrBotNotFound.Error())
			return
		}
		for i := len(messages) - 1; i >= len(before); i-- {
			if messages[i].Status == bus.StatusDenied || messages[i].Status == bus.StatusFailed {
				writeJSON(w, http.StatusOK, struct {
					Envelope bus.Envelope   `json:"envelope"`
					Messages []bus.Envelope `json:"messages"`
				}{Envelope: messages[i], Messages: messages})
				return
			}
		}
		writeError(w, http.StatusInternalServerError, sendErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Envelope bus.Envelope   `json:"envelope"`
		Messages []bus.Envelope `json:"messages"`
	}{Envelope: reply, Messages: messages})
}

func newTraceID() (string, error) {
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("new trace ID: %w", err)
	}
	return hex.EncodeToString(id[:]), nil
}
