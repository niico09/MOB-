package bot

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

const (
	contextFile = "index.md"
	skillFile   = "skill.md"
	skillsDir   = "skills"
	sharedDir   = "shared"
)

// Tree is the immutable result of scanning a MOB project.
type Tree struct {
	nodes  map[string]*Node
	root   Config
	shared []Skill
}

// Get returns the node at a slash-separated project-relative path.
func (t *Tree) Get(p string) (*Node, bool) {
	n, ok := t.nodes[path.Clean(p)]
	return n, ok
}

// Shared returns a copy of the skills declared in shared/skills.
func (t *Tree) Shared() []Skill {
	return append([]Skill(nil), t.shared...)
}

// Nodes returns every bot sorted by path.
func (t *Tree) Nodes() []*Node {
	out := make([]*Node, 0, len(t.nodes))
	for _, n := range t.nodes {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// Scan walks the family roots of a project and builds its bot tree.
// Directories named "skills", directories holding a skill.md and hidden
// directories are not bots.
func Scan(fsys fs.FS) (*Tree, error) {
	rootCfg, err := readConfig(fsys, ".")
	if err != nil {
		return nil, err
	}
	shared, err := skillsIn(fsys, path.Join(sharedDir, skillsDir), SourceShared, "")
	if err != nil {
		return nil, err
	}
	t := &Tree{nodes: map[string]*Node{}, root: rootCfg, shared: shared}
	for _, fam := range Families {
		if err := t.scanFamily(fsys, fam); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func (t *Tree) scanFamily(fsys fs.FS, fam Family) error {
	err := fs.WalkDir(fsys, string(fam), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if p != string(fam) && !isBotDir(fsys, p, d.Name()) {
			return fs.SkipDir
		}
		n, err := loadNode(fsys, p, fam)
		if err != nil {
			return err
		}
		t.nodes[p] = n
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil // a project may contain only one family
	}
	return err
}

func isBotDir(fsys fs.FS, p, name string) bool {
	if name == skillsDir || strings.HasPrefix(name, ".") {
		return false
	}
	return !exists(fsys, path.Join(p, skillFile))
}

func loadNode(fsys fs.FS, p string, fam Family) (*Node, error) {
	cfg, err := readConfig(fsys, p)
	if err != nil {
		return nil, err
	}
	ctx, err := readOptional(fsys, path.Join(p, contextFile))
	if err != nil {
		return nil, err
	}
	skills, err := localSkills(fsys, p)
	if err != nil {
		return nil, err
	}
	return &Node{Path: p, Family: fam, Context: ctx, Skills: skills, Config: cfg}, nil
}

// localSkills finds skills declared by the bot at dir: dir/skills/* and
// direct child directories that contain a skill.md.
func localSkills(fsys fs.FS, dir string) ([]Skill, error) {
	skills, err := skillsIn(fsys, path.Join(dir, skillsDir), SourceLocal, dir)
	if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	for _, e := range entries {
		sp := path.Join(dir, e.Name(), skillFile)
		if e.IsDir() && exists(fsys, sp) {
			skills = append(skills, Skill{Name: e.Name(), Path: sp, Source: SourceLocal, Owner: dir})
		}
	}
	return skills, nil
}

// skillsIn lists dir/<name>.md and dir/<name>/skill.md; a missing dir is empty.
func skillsIn(fsys fs.FS, dir string, src Source, owner string) ([]Skill, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var out []Skill
	for _, e := range entries {
		name := e.Name()
		switch {
		case !e.IsDir() && strings.HasSuffix(name, ".md"):
			out = append(out, Skill{Name: strings.TrimSuffix(name, ".md"), Path: path.Join(dir, name), Source: src, Owner: owner})
		case e.IsDir() && exists(fsys, path.Join(dir, name, skillFile)):
			out = append(out, Skill{Name: name, Path: path.Join(dir, name, skillFile), Source: src, Owner: owner})
		}
	}
	return out, nil
}

func readOptional(fsys fs.FS, p string) (string, error) {
	data, err := fs.ReadFile(fsys, p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", p, err)
	}
	return string(data), nil
}

func exists(fsys fs.FS, p string) bool {
	_, err := fs.Stat(fsys, p)
	return err == nil
}
