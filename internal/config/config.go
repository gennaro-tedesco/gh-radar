// Package config loads and atomically saves gh-radar preferences.
// FEATURE: Configuration
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const Version = 1

type Config struct {
	Version           int    `json:"version"`
	RefreshInterval   string `json:"refreshInterval"`
	HistoryWindow     string `json:"historyWindow"`
	IconMode          string `json:"iconMode"`
	Theme             string `json:"theme"`
	ShowPreview       bool   `json:"showPreview"`
	GroupByRepository bool   `json:"groupByRepository"`
	ExcludePattern    string `json:"excludePattern"`
}

func Default() Config {
	return Config{
		Version: Version, RefreshInterval: "60s", HistoryWindow: "168h",
		IconMode: "nerd", Theme: "charm",
		ShowPreview: true,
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
	history, err := time.ParseDuration(c.HistoryWindow)
	if err != nil || history <= 0 {
		return errors.New("historyWindow must be a positive duration")
	}
	if c.IconMode != "ascii" && c.IconMode != "nerd" {
		return errors.New("iconMode must be ascii or nerd")
	}
	if !ValidTheme(c.Theme) {
		return fmt.Errorf("unknown theme %q", c.Theme)
	}
	if _, err := CompileExclude(c.ExcludePattern); err != nil {
		return err
	}
	return nil
}

func CompileExclude(pattern string) ([]*regexp.Regexp, error) {
	var result []*regexp.Regexp
	for _, part := range strings.Split(pattern, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		expression, err := regexp.Compile(part)
		if err != nil {
			return nil, fmt.Errorf("invalid exclude pattern %q: %w", part, err)
		}
		result = append(result, expression)
	}
	return result, nil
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
	return filepath.Join(root, "gh-radar", "config.json"), nil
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
