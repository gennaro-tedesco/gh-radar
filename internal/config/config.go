// Package config loads and atomically saves gh-glance preferences.
// FEATURE: Configuration
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const Version = 1

type Config struct {
	Version                     int    `json:"version"`
	RefreshInterval             string `json:"refreshInterval"`
	HistoryWindow               string `json:"historyWindow"`
	HighlightMode               string `json:"highlightMode"`
	IconMode                    string `json:"iconMode"`
	Theme                       string `json:"theme"`
	ShowPreview                 bool   `json:"showPreview"`
	OrganizationRefreshInterval string `json:"organizationRefreshInterval"`
	GroupByRepository           bool   `json:"groupByRepository"`
}

func Default() Config {
	return Config{
		Version: Version, RefreshInterval: "60s", HistoryWindow: "168h",
		HighlightMode: "cell", IconMode: "nerd", Theme: "charm",
		ShowPreview: true, OrganizationRefreshInterval: "15m",
	}
}

func (c Config) Validate() error {
	if c.Version != Version {
		return fmt.Errorf("unsupported config version %d", c.Version)
	}
	refresh, err := time.ParseDuration(c.RefreshInterval)
	if err != nil || refresh < 15*time.Second {
		return errors.New("refreshInterval must be a duration of at least 15s")
	}
	for name, value := range map[string]string{
		"historyWindow":               c.HistoryWindow,
		"organizationRefreshInterval": c.OrganizationRefreshInterval,
	} {
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return fmt.Errorf("%s must be a positive duration", name)
		}
	}
	if c.IconMode != "ascii" && c.IconMode != "nerd" {
		return errors.New("iconMode must be ascii or nerd")
	}
	if !ValidTheme(c.Theme) {
		return fmt.Errorf("unknown theme %q", c.Theme)
	}
	if c.HighlightMode != "cell" {
		return errors.New("highlightMode must be cell")
	}
	return nil
}

var ThemeNames = []string{
	"charm", "ansi", "catppuccin-mocha", "catppuccin-latte", "dracula",
	"nord", "tokyo-night", "gruvbox-dark", "rose-pine", "solarized-dark",
}

func ValidTheme(value string) bool {
	for _, name := range ThemeNames {
		if value == name {
			return true
		}
	}
	return false
}

func Path() (string, error) {
	root := os.Getenv("XDG_CONFIG_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, ".config")
	}
	if !filepath.IsAbs(root) {
		return "", errors.New("XDG_CONFIG_HOME must be an absolute path")
	}
	return filepath.Join(root, "gh-glance", "config.json"), nil
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, err
	}
	var value Config
	if err := json.Unmarshal(data, &value); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	if value.Theme == "" {
		value.Theme = Default().Theme
	}
	if err := value.Validate(); err != nil {
		return Config{}, err
	}
	return value, nil
}

func Save(path string, value Config) error {
	if err := value.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicWrite(path, data)
}

func atomicWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temp, path)
}
