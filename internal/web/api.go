package web

import (
	"errors"
	"net/http"
	"os"
	"path"

	"mob/internal/bot"
	"mob/internal/bus"
	"mob/internal/project"
	"mob/internal/provider"
)

type projectView struct {
	Bot        string       `json:"bot"`
	Kind       project.Kind `json:"kind"`
	Repo       string       `json:"repo"`
	FlowKey    string       `json:"flow_key"`
	BaseBranch string       `json:"base_branch"`
	Workers    []string     `json:"workers"`
}

type projectDetails struct {
	projectView
	Flow project.FlowRepo `json:"flow"`
}

func viewProject(p project.Project) projectView {
	workers := append([]string{}, p.Workers...)
	return projectView{
		Bot: p.Bot, Kind: p.Kind, Repo: p.Repo, FlowKey: p.FlowKey,
		BaseBranch: p.BaseBranch, Workers: workers,
	}
}

func (s *server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	tree, err := bot.Scan(os.DirFS(s.root))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	global, globalExists, err := s.globalScope()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	projects, err := project.NewService(s.root, project.GitCLI{Runner: s.runner})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	projectList, err := projects.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.busMu.Lock()
	messages, err := s.log.Read(bus.Filter{})
	s.busMu.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	type botView struct {
		Path   string     `json:"path"`
		Family bot.Family `json:"family"`
		Name   string     `json:"name"`
	}
	nodes := tree.Nodes()
	bots := make([]botView, 0, len(nodes))
	for _, node := range nodes {
		bots = append(bots, botView{Path: node.Path, Family: node.Family, Name: path.Base(node.Path)})
	}
	providerNames := provider.Names()
	available := make(map[string]bool, len(providerNames))
	for _, name := range providerNames {
		if s.lookPath != nil {
			_, err := s.lookPath(name)
			available[name] = err == nil
		} else {
			available[name] = false
		}
	}
	projectViews := make([]projectView, 0, len(projectList))
	for _, p := range projectList {
		projectViews = append(projectViews, viewProject(p))
	}
	if messages == nil {
		messages = []bus.Envelope{}
	}
	writeJSON(w, http.StatusOK, struct {
		Root               string          `json:"root"`
		GlobalDir          string          `json:"globalDir"`
		GlobalExists       bool            `json:"globalExists"`
		GlobalIndex        string          `json:"globalIndex"`
		GlobalSkills       []bot.Skill     `json:"globalSkills"`
		SharedSkills       []bot.Skill     `json:"sharedSkills"`
		Providers          []string        `json:"providers"`
		ProvidersAvailable map[string]bool `json:"providersAvailable"`
		Bots               []botView       `json:"bots"`
		Projects           []projectView   `json:"projects"`
		Messages           []bus.Envelope  `json:"messages"`
	}{
		Root: s.root, GlobalDir: s.globalDir, GlobalExists: globalExists,
		GlobalIndex: global.Context, GlobalSkills: nonNilSkills(global.Skills),
		SharedSkills: nonNilSkills(tree.Shared()), Providers: providerNames,
		ProvidersAvailable: available, Bots: bots, Projects: projectViews, Messages: messages,
	})
}

func nonNilSkills(skills []bot.Skill) []bot.Skill {
	if skills == nil {
		return []bot.Skill{}
	}
	return skills
}

func (s *server) handleBot(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	resolver, err := s.resolver()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	botPath := cleanBotPath(r.URL.Query().Get("path"))
	res, err := resolver.Resolve(botPath, bot.Options{DisableGlobal: r.URL.Query().Get("noGlobal") == "1"})
	if err != nil {
		writeResolutionError(w, err)
		return
	}
	var details *projectDetails
	service, err := project.NewService(s.root, project.GitCLI{Runner: s.runner})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	p, err := service.Load(botPath)
	switch {
	case err == nil:
		details = &projectDetails{projectView: viewProject(p), Flow: project.FlowEntry(p)}
	case !errors.Is(err, project.ErrNotProject):
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Resolution bot.Resolution  `json:"resolution"`
		Project    *projectDetails `json:"project"`
	}{Resolution: res, Project: details})
}
