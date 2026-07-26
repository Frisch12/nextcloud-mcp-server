package nextcloud

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type InstanceConfig struct {
	Host     string `json:"host"`
	Username string `json:"username"`
	Password string `json:"password"`
	Insecure bool   `json:"insecure,omitempty"`
	// Timezone is the IANA name (e.g. "Europe/Berlin") that naive datetimes in
	// tool arguments are interpreted in. Empty falls back to $TZ, then UTC.
	Timezone string `json:"timezone,omitempty"`
}

type Config struct {
	DefaultInstance string                    `json:"default_instance"`
	Instances       map[string]InstanceConfig `json:"instances"`
}

func DefaultConfigPath() string {
	if p := os.Getenv("NEXTCLOUD_MCP_CONFIG"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(home, ".config", "nextcloud-mcp", "config.json")
}

func LoadConfig(path string) (*Config, error) {
	cfg := &Config{Instances: make(map[string]InstanceConfig)}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("read config: %w", err)
	}

	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if cfg.Instances == nil {
		cfg.Instances = make(map[string]InstanceConfig)
	}
	return cfg, nil
}

func SaveConfig(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	return os.WriteFile(path, data, 0600)
}

func (c *Config) AddInstance(name string, inst InstanceConfig) {
	c.Instances[name] = inst
	if c.DefaultInstance == "" {
		c.DefaultInstance = name
	}
}

func (c *Config) RemoveInstance(name string) error {
	if _, ok := c.Instances[name]; !ok {
		return fmt.Errorf("instance %q not found", name)
	}
	delete(c.Instances, name)
	if c.DefaultInstance == name {
		c.DefaultInstance = ""
		for k := range c.Instances {
			c.DefaultInstance = k
			break
		}
	}
	return nil
}

func (c *Config) SetDefault(name string) error {
	if _, ok := c.Instances[name]; !ok {
		return fmt.Errorf("instance %q not found", name)
	}
	c.DefaultInstance = name
	return nil
}
