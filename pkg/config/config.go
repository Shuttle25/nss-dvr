// Package config loads the shared nssdvr settings file (default ~/.nssdvr.yaml).
//
// Site-specific values (DVR address, password, camera names) live only in this
// file, never in the source code. Example: nssdvr.example.yaml.
package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Config is the on-disk settings file. Command-line flags override it.
type Config struct {
	Host     string `yaml:"host"`     // DVR address, required
	Port     int    `yaml:"port"`     // default 7000
	Username string `yaml:"username"` // default "admin" (factory default)
	Password string `yaml:"password"` // default "000000" (factory default)

	// nssdvr-web
	Listen string `yaml:"listen"` // default "127.0.0.1:8090"

	RemoteListen       string `yaml:"remote_listen"`        // default "127.0.0.1:8091"
	RemotePasswordHash string `yaml:"remote_password_hash"` // bcrypt; empty disables the remote listener
	DataDir            string `yaml:"data_dir"`             // default ~/.local/share/nssdvr
	BackupsKeep        int    `yaml:"backups_keep"`         // default 50

	// Optional display names by 0-based channel; they override the titles
	// configured on the DVR. Example: {0: "Front door"}
	Cameras map[int]string `yaml:"cameras"`
}

// DefaultPath returns ~/.nssdvr.yaml.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".nssdvr.yaml"
	}
	return filepath.Join(home, ".nssdvr.yaml")
}

// Load reads path (DefaultPath() if empty) and fills in defaults.
// A missing file is not an error when path was not given explicitly.
func Load(path string) (Config, error) {
	explicit := path != ""
	if !explicit {
		path = DefaultPath()
	}
	c := Config{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(data, &c); err != nil {
			return c, fmt.Errorf("config %s: %w", path, err)
		}
	case os.IsNotExist(err) && !explicit:
		// no file: defaults only
	default:
		return c, fmt.Errorf("config: %w", err)
	}
	if c.Port == 0 {
		c.Port = 7000
	}
	if c.Username == "" {
		c.Username = "admin"
	}
	if c.Password == "" {
		c.Password = "000000"
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8090"
	}
	if c.RemoteListen == "" {
		c.RemoteListen = "127.0.0.1:8091"
	}
	if c.DataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return Config{}, fmt.Errorf("data_dir is not set and the home directory is unknown: %v", err)
		}
		c.DataDir = filepath.Join(home, ".local/share/nssdvr")
	}
	if c.BackupsKeep == 0 {
		c.BackupsKeep = 50
	}
	return c, nil
}
