// Package project manages work projects: bots under trabajo/ linked to a
// code repository and to a herdr-flow team of workers.
package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"mob/internal/bot"
)

// Kind tells how a project was added.
type Kind string

const (
	Existing   Kind = "existing"
	Greenfield Kind = "greenfield"
)

var (
	ErrNotProject     = errors.New("bot is not a project")
	ErrAlreadyProject = errors.New("bot is already a project")
	ErrNotWorkBot     = errors.New("projects live under trabajo/<name>")
)

// DefaultWorkers is the README's default team: developer, QA and tests.
var DefaultWorkers = []string{"dev", "qa", "tst"}

// DefaultBaseBranch is used when a project does not set one.
const DefaultBaseBranch = "main"

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Config is the [project] section of a bot's mob.toml.
type Config struct {
	Kind       Kind     `toml:"kind"`
	Repo       string   `toml:"repo"`
	FlowKey    string   `toml:"flow_key"`
	BaseBranch string   `toml:"base_branch"`
	Workers    []string `toml:"workers"`
}

// Project is a work bot with its project configuration.
type Project struct {
	Bot string
	Config
}

type configFile struct {
	Project *Config `toml:"project"`
}

// Git is the subset of git operations projects need.
type Git interface {
	IsRepo(ctx context.Context, path string) bool
	Init(ctx context.Context, path, branch string) error
}

// Service adds and reads projects inside a MOB root.
type Service struct {
	root string
	git  Git
}

// NewService returns a Service for the MOB project at root.
func NewService(root string, git Git) (*Service, error) {
	if git == nil {
		return nil, errors.New("project service: git is nil")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("project service: %w", err)
	}
	return &Service{root: abs, git: git}, nil
}

// AddRequest describes a project to add. Empty optional fields get defaults:
// FlowKey from the repo directory name, BaseBranch "main", DefaultWorkers.
type AddRequest struct {
	Bot        string
	Kind       Kind
	Repo       string // absolute path
	FlowKey    string
	BaseBranch string
	Workers    []string
}

// Add validates req, prepares the repository (git init for greenfield) and
// writes the bot's index.md (if missing) and [project] section.
func (s *Service) Add(ctx context.Context, req AddRequest) (Project, error) {
	p, err := normalize(req)
	if err != nil {
		return Project{}, err
	}
	if _, err := s.Load(p.Bot); err == nil {
		return Project{}, fmt.Errorf("%w: %s", ErrAlreadyProject, p.Bot)
	} else if !errors.Is(err, ErrNotProject) {
		return Project{}, err
	}
	if err := s.prepareRepo(ctx, p.Config); err != nil {
		return Project{}, err
	}
	if err := s.writeBot(p); err != nil {
		return Project{}, err
	}
	return p, nil
}

func normalize(req AddRequest) (Project, error) {
	botPath := path.Clean(filepath.ToSlash(req.Bot))
	if !strings.HasPrefix(botPath, string(bot.Work)+"/") {
		return Project{}, fmt.Errorf("%w: got %q", ErrNotWorkBot, req.Bot)
	}
	if req.Kind != Existing && req.Kind != Greenfield {
		return Project{}, fmt.Errorf("project kind must be %q or %q, got %q", Existing, Greenfield, req.Kind)
	}
	if !filepath.IsAbs(req.Repo) {
		return Project{}, fmt.Errorf("repo path must be absolute, got %q", req.Repo)
	}
	cfg := Config{
		Kind:       req.Kind,
		Repo:       filepath.Clean(req.Repo),
		FlowKey:    req.FlowKey,
		BaseBranch: req.BaseBranch,
		Workers:    req.Workers,
	}
	if cfg.FlowKey == "" {
		cfg.FlowKey = slug(filepath.Base(cfg.Repo))
	}
	if !namePattern.MatchString(cfg.FlowKey) {
		return Project{}, fmt.Errorf("flow key %q must match %s", cfg.FlowKey, namePattern)
	}
	if cfg.BaseBranch == "" {
		cfg.BaseBranch = DefaultBaseBranch
	}
	if len(cfg.Workers) == 0 {
		cfg.Workers = append([]string(nil), DefaultWorkers...)
	}
	seen := map[string]bool{}
	for _, w := range cfg.Workers {
		if !namePattern.MatchString(w) || seen[w] {
			return Project{}, fmt.Errorf("workers must be unique names matching %s, got %v", namePattern, cfg.Workers)
		}
		seen[w] = true
	}
	return Project{Bot: botPath, Config: cfg}, nil
}

func (s *Service) prepareRepo(ctx context.Context, cfg Config) error {
	if cfg.Kind == Existing {
		if !s.git.IsRepo(ctx, cfg.Repo) {
			return fmt.Errorf("existing project: %s is not a git repository", cfg.Repo)
		}
		return nil
	}
	entries, err := os.ReadDir(cfg.Repo)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("greenfield project: %w", err)
	case len(entries) > 0:
		return fmt.Errorf("greenfield project: %s is not empty", cfg.Repo)
	}
	if err := os.MkdirAll(cfg.Repo, 0o755); err != nil {
		return fmt.Errorf("greenfield project: %w", err)
	}
	return s.git.Init(ctx, cfg.Repo, cfg.BaseBranch)
}

func (s *Service) writeBot(p Project) error {
	dir := filepath.Join(s.root, filepath.FromSlash(p.Bot))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	index := filepath.Join(dir, "index.md")
	if _, err := os.Stat(index); errors.Is(err, fs.ErrNotExist) {
		content := fmt.Sprintf("# %s\n\nRepository: %s\nWorkers: %s\n", path.Base(p.Bot), p.Repo, strings.Join(p.Workers, ", "))
		if err := os.WriteFile(index, []byte(content), 0o644); err != nil {
			return err
		}
	}
	var section bytes.Buffer
	if err := toml.NewEncoder(&section).Encode(configFile{Project: &p.Config}); err != nil {
		return fmt.Errorf("encode project: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, bot.ConfigFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append([]byte("\n"), section.Bytes()...)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Load reads the [project] section of a bot.
func (s *Service) Load(botPath string) (Project, error) {
	botPath = path.Clean(filepath.ToSlash(botPath))
	file := filepath.Join(s.root, filepath.FromSlash(botPath), bot.ConfigFile)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return Project{}, fmt.Errorf("%w: %s", ErrNotProject, botPath)
	}
	if err != nil {
		return Project{}, err
	}
	var cf configFile
	if err := toml.Unmarshal(data, &cf); err != nil {
		return Project{}, fmt.Errorf("parse %s: %w", file, err)
	}
	if cf.Project == nil {
		return Project{}, fmt.Errorf("%w: %s", ErrNotProject, botPath)
	}
	return Project{Bot: botPath, Config: *cf.Project}, nil
}

// List returns every project under trabajo/, sorted by bot path.
func (s *Service) List() ([]Project, error) {
	tree, err := bot.Scan(os.DirFS(s.root))
	if err != nil {
		return nil, err
	}
	var out []Project
	for _, n := range tree.Nodes() {
		if n.Family != bot.Work {
			continue
		}
		p, err := s.Load(n.Path)
		if errors.Is(err, ErrNotProject) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Bot < out[j].Bot })
	return out, nil
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}
