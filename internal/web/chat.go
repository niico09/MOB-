package web

import (
	"errors"
	"net/http"
	"strings"
	"sync"

	"mob/internal/bot"
	"mob/internal/chat"
	"mob/internal/provider"
)

type chatRequest struct {
	Bot      string `json:"bot"`
	Message  string `json:"message"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	NoGlobal bool   `json:"noGlobal"`
}

type sessionKey struct {
	bot      string
	provider string
	model    string
	noGlobal bool
}

type sessionEntry struct {
	mu      sync.Mutex
	session *chat.Session
}

func (s *server) handleChat(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req chatRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		writeError(w, http.StatusBadRequest, "message is required")
		return
	}
	res, key, err := s.resolveConversation(req)
	if err != nil {
		writeResolutionError(w, err)
		return
	}

	s.sessionsMu.Lock()
	entry := s.sessions[key]
	if entry == nil {
		session, err := s.newSession(res, req.Provider, req.Model)
		if err != nil {
			s.sessionsMu.Unlock()
			if errors.Is(err, provider.ErrUnknownProvider) {
				writeError(w, http.StatusBadRequest, err.Error())
			} else {
				writeError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}
		entry = &sessionEntry{session: session}
		s.sessions[key] = entry
	}
	s.sessionsMu.Unlock()

	entry.mu.Lock()
	reply, err := entry.session.Send(r.Context(), req.Message)
	entry.mu.Unlock()
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"reply": reply})
}

func (s *server) handleChatReset(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req chatRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, key, err := s.resolveConversation(req)
	if err != nil {
		writeResolutionError(w, err)
		return
	}
	s.sessionsMu.Lock()
	delete(s.sessions, key)
	s.sessionsMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) resolveConversation(req chatRequest) (bot.Resolution, sessionKey, error) {
	resolver, err := s.resolver()
	if err != nil {
		return bot.Resolution{}, sessionKey{}, err
	}
	res, err := resolver.Resolve(cleanBotPath(req.Bot), bot.Options{DisableGlobal: req.NoGlobal})
	if err != nil {
		return bot.Resolution{}, sessionKey{}, err
	}
	key := sessionKey{
		bot: res.Bot, provider: firstNonEmpty(req.Provider, res.Provider, provider.Default),
		model: firstNonEmpty(req.Model, res.Model), noGlobal: req.NoGlobal,
	}
	return res, key, nil
}

func (s *server) newSession(res bot.Resolution, providerName, model string) (*chat.Session, error) {
	p, err := provider.New(firstNonEmpty(providerName, res.Provider, provider.Default), s.runner)
	if err != nil {
		return nil, err
	}
	return chat.NewSession(p, res, chat.Options{Model: firstNonEmpty(model, res.Model), Dir: s.root})
}
