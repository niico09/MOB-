// Package bot models the MOB bot tree and resolves the effective context,
// skills and MCP connectors of a bot from its position in that tree.
package bot

import "errors"

// Family is one of the two top-level bot families.
type Family string

const (
	Personal Family = "personales"
	Work     Family = "trabajo"
)

// Families lists the directories scanned as family roots, in display order.
var Families = []Family{Personal, Work}

// Source tells where a resolved skill came from.
type Source string

const (
	SourceLocal     Source = "local"
	SourceInherited Source = "inherited"
	SourceShared    Source = "shared"
	SourceGlobal    Source = "global"
)

// ErrBotNotFound is returned when a bot path does not exist in the tree.
var ErrBotNotFound = errors.New("bot not found")

// Skill is a markdown instruction file a bot can use.
type Skill struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Source Source `json:"source"`
	// Owner is the bot path that declares the skill; empty for shared/global.
	Owner string `json:"owner,omitempty"`
}

// MCPServer declares an MCP connector available to a bot.
type MCPServer struct {
	Name    string            `toml:"name" json:"name"`
	Command string            `toml:"command" json:"command"`
	Args    []string          `toml:"args" json:"args,omitempty"`
	Env     map[string]string `toml:"env" json:"env,omitempty"`
}

// Node is one bot: a directory under a family root.
type Node struct {
	Path    string
	Family  Family
	Context string
	Skills  []Skill
	Config  Config
}

// ContextLayer is one index.md contribution to a resolved context.
type ContextLayer struct {
	Source  string `json:"source"`
	Content string `json:"content"`
}

// Resolution is the effective view of a bot after applying inheritance.
type Resolution struct {
	Bot           string `json:"bot"`
	Family        Family `json:"family"`
	InheritGlobal bool   `json:"inherit_global"`
	Provider      string `json:"provider,omitempty"`
	Model         string `json:"model,omitempty"`
	// AllowFrom lists bot path prefixes ("*" for any) of other families
	// allowed to message this bot. Rules accumulate along the chain.
	AllowFrom []string       `json:"allow_from,omitempty"`
	Context   []ContextLayer `json:"context"`
	Skills    []Skill        `json:"skills"`
	MCP       []MCPServer    `json:"mcp"`
}
