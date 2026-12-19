package web

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"mob/internal/bot"
	"mob/internal/project"
)

func (s *server) handleArm(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Bot       string `json:"bot"`
		Worktrees int    `json:"worktrees"`
		Branch    string `json:"branch"`
		DryRun    bool   `json:"dryRun"`
	}
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	botPath := cleanBotPath(req.Bot)
	resolver, err := s.resolver()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := resolver.Resolve(botPath, bot.Options{}); err != nil {
		writeResolutionError(w, err)
		return
	}
	service, err := project.NewService(s.root, project.GitCLI{Runner: s.runner})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	p, err := service.Load(botPath)
	if errors.Is(err, project.ErrNotProject) {
		writeError(w, http.StatusNotFound, project.ErrNotProject.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	commands, err := project.ArmCommands(p, project.ArmOptions{
		Worktrees: req.Worktrees, Branch: req.Branch, DryRun: req.DryRun,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	response := struct {
		Commands []string `json:"commands"`
		Output   string   `json:"output"`
		Error    string   `json:"error"`
	}{Commands: make([]string, 0, len(commands))}
	var output strings.Builder
	for _, command := range commands {
		line := commandLine(command)
		response.Commands = append(response.Commands, line)
		output.WriteString("$ " + line + "\n")
		commandOutput, runErr := s.runner.Run(r.Context(), command)
		output.WriteString(commandOutput)
		if runErr != nil {
			response.Error = runErr.Error()
			response.Output = output.String()
			writeJSON(w, http.StatusOK, response)
			return
		}
	}
	response.Output = output.String()
	writeJSON(w, http.StatusOK, response)
}

func (s *server) handleProjects(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Bot        string   `json:"bot"`
		Kind       string   `json:"kind"`
		Repo       string   `json:"repo"`
		FlowKey    string   `json:"flowKey"`
		BaseBranch string   `json:"baseBranch"`
		Workers    []string `json:"workers"`
	}
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	repo, err := s.expandRepo(req.Repo)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	service, err := project.NewService(s.root, project.GitCLI{Runner: s.runner})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := service.Add(r.Context(), project.AddRequest{
		Bot: cleanBotPath(req.Bot), Kind: project.Kind(req.Kind), Repo: repo,
		FlowKey: req.FlowKey, BaseBranch: req.BaseBranch, Workers: req.Workers,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		Project projectView `json:"project"`
	}{Project: viewProject(p)})
}

func (s *server) expandRepo(repo string) (string, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return "", errors.New("repo is required")
	}
	if repo == "~" || strings.HasPrefix(repo, "~/") {
		home := s.getenv("HOME")
		if home == "" {
			return "", errors.New("HOME is not set")
		}
		if repo == "~" {
			repo = home
		} else {
			repo = filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(repo, "~/")))
		}
	}
	return filepath.Abs(repo)
}
