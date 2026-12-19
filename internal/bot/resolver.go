package bot

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// GlobalScope holds preferences and skills defined outside the project.
type GlobalScope struct {
	Context string
	Skills  []Skill
}

// LoadGlobal reads index.md and skills/ from the global directory.
// A nil fsys means there is no global directory.
func LoadGlobal(fsys fs.FS) (GlobalScope, error) {
	if fsys == nil {
		return GlobalScope{}, nil
	}
	ctx, err := readOptional(fsys, contextFile)
	if err != nil {
		return GlobalScope{}, err
	}
	skills, err := skillsIn(fsys, skillsDir, SourceGlobal, "")
	if err != nil {
		return GlobalScope{}, err
	}
	return GlobalScope{Context: ctx, Skills: skills}, nil
}

// Options tune a single resolution.
type Options struct {
	// DisableGlobal excludes global scope regardless of mob.toml.
	DisableGlobal bool
}

// Resolver computes the effective view of bots in a scanned tree.
//
// Precedence for skills and MCP servers with the same name is nearest-first:
// the bot itself, then its ancestors, then shared, then global.
// Context layers are ordered general to specific: global, ancestors, bot.
type Resolver struct {
	tree   *Tree
	global GlobalScope
}

// NewResolver builds a Resolver; tree is required.
func NewResolver(tree *Tree, global GlobalScope) (*Resolver, error) {
	if tree == nil {
		return nil, fmt.Errorf("new resolver: tree is nil")
	}
	return &Resolver{tree: tree, global: global}, nil
}

// Resolve returns the effective context, skills and MCP servers of a bot.
func (r *Resolver) Resolve(botPath string, opts Options) (Resolution, error) {
	node, ok := r.tree.Get(botPath)
	if !ok {
		return Resolution{}, fmt.Errorf("%w: %s", ErrBotNotFound, botPath)
	}
	chain := r.chain(node) // nearest first
	inherit := r.inheritGlobal(chain) && !opts.DisableGlobal

	return Resolution{
		Bot:           node.Path,
		Family:        node.Family,
		InheritGlobal: inherit,
		Context:       r.context(chain, inherit),
		Skills:        r.skills(node, chain, inherit),
		Provider:      nearest(chain, r.tree.root, func(c Config) string { return c.Provider }),
		Model:         nearest(chain, r.tree.root, func(c Config) string { return c.Model }),
		AllowFrom:     allowFrom(chain, r.tree.root),
		MCP:           mcp(chain, r.tree.root),
	}, nil
}

// chain returns the node and its ancestor bots, nearest first.
func (r *Resolver) chain(node *Node) []*Node {
	var out []*Node
	parts := strings.Split(node.Path, "/")
	for i := len(parts); i > 0; i-- {
		if n, ok := r.tree.Get(path.Join(parts[:i]...)); ok {
			out = append(out, n)
		}
	}
	return out
}

func (r *Resolver) inheritGlobal(chain []*Node) bool {
	for _, n := range chain {
		if n.Config.InheritGlobal != nil {
			return *n.Config.InheritGlobal
		}
	}
	if r.tree.root.InheritGlobal != nil {
		return *r.tree.root.InheritGlobal
	}
	return true
}

func (r *Resolver) context(chain []*Node, inherit bool) []ContextLayer {
	var layers []ContextLayer
	if inherit && r.global.Context != "" {
		layers = append(layers, ContextLayer{Source: "global", Content: r.global.Context})
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if c := chain[i].Context; c != "" {
			layers = append(layers, ContextLayer{Source: chain[i].Path, Content: c})
		}
	}
	return layers
}

func (r *Resolver) skills(node *Node, chain []*Node, inherit bool) []Skill {
	seen := map[string]bool{}
	var out []Skill
	add := func(s Skill) {
		if !seen[s.Name] {
			seen[s.Name] = true
			out = append(out, s)
		}
	}
	for _, n := range chain {
		for _, s := range n.Skills {
			if n != node {
				s.Source = SourceInherited
			}
			add(s)
		}
	}
	for _, s := range r.tree.shared {
		add(s)
	}
	if inherit {
		for _, s := range r.global.Skills {
			add(s)
		}
	}
	return out
}

func mcp(chain []*Node, root Config) []MCPServer {
	seen := map[string]bool{}
	var out []MCPServer
	configs := make([]Config, 0, len(chain)+1)
	for _, n := range chain {
		configs = append(configs, n.Config)
	}
	configs = append(configs, root)
	for _, c := range configs {
		for _, m := range c.MCP {
			if !seen[m.Name] {
				seen[m.Name] = true
				out = append(out, m)
			}
		}
	}
	return out
}

// nearest returns the first non-empty value of field along the chain,
// falling back to the root config.
func nearest(chain []*Node, root Config, field func(Config) string) string {
	for _, n := range chain {
		if v := field(n.Config); v != "" {
			return v
		}
	}
	return field(root)
}

// allowFrom returns the sorted union of allow_from rules along the chain
// and the root config.
func allowFrom(chain []*Node, root Config) []string {
	set := map[string]bool{}
	for _, n := range chain {
		for _, p := range n.Config.AllowFrom {
			set[p] = true
		}
	}
	for _, p := range root.AllowFrom {
		set[p] = true
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
