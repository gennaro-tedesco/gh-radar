// Package ui contains reusable terminal components.
// FEATURE: Interactive Settings
package ui

import "github.com/gennaro-tedesco/gh-radar/internal/config"

type Settings struct {
	Cursor      int
	Tab         int
	Scroll      [3]int
	Refresh     string
	History     string
	IconMode    string
	ShowPreview bool
	Theme       string
	Grouped     bool
	Exclude     string
	LastExclude string
	Editing     bool
	Input       string
	InputErr    string
}

func NewSettings(value config.Config, width, height int) *Settings {
	settings := &Settings{
		Refresh: value.RefreshInterval, History: value.HistoryWindow,
		IconMode: value.IconMode, ShowPreview: value.ShowPreview, Theme: value.Theme,
		Grouped: value.GroupByRepository, Exclude: value.ExcludePattern,
	}
	return settings
}

func (s *Settings) Config(base config.Config) config.Config {
	base.RefreshInterval = s.Refresh
	base.HistoryWindow = s.History
	base.IconMode = s.IconMode
	base.ShowPreview = s.ShowPreview
	base.Theme = s.Theme
	base.GroupByRepository = s.Grouped
	base.ExcludePattern = s.Exclude
	return base
}
