package bot

import (
	"errors"
	"fmt"
	"io/fs"
	"path"

	"github.com/BurntSushi/toml"
)

// ConfigFile is the per-node configuration file name.
const ConfigFile = "mob.toml"

// Config is the content of a mob.toml file. Unset fields inherit from ancestors.
type Config struct {
	InheritGlobal *bool       `toml:"inherit_global"`
	Provider      string      `toml:"provider"`
	Model         string      `toml:"model"`
	AllowFrom     []string    `toml:"allow_from"`
	MCP           []MCPServer `toml:"mcp"`
}

// readConfig loads dir/mob.toml; a missing file yields an empty Config.
func readConfig(fsys fs.FS, dir string) (Config, error) {
	p := path.Join(dir, ConfigFile)
	data, err := fs.ReadFile(fsys, p)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", p, err)
	}
	var cfg Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", p, err)
	}
	for i, m := range cfg.MCP {
		if m.Name == "" || m.Command == "" {
			return Config{}, fmt.Errorf("parse %s: mcp[%d] requires name and command", p, i)
		}
	}
	return cfg, nil
}
