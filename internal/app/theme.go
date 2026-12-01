// Package app defines named terminal color palettes shared with az9s.
// FEATURE: Theme Selection
package app

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

type palette struct {
	Accent    string
	AccentDim string
	Text      string
	Subtext   string
	Muted     string
	TitleFG   string
	TitleBG   string
	Error     string
	Success   string
	Warning   string
	Highlight string
	Selected  string
}

var palettes = map[string]palette{
	"charm":            {Accent: "#EE6FF8", AccentDim: "#AD58B4", Text: "#DDDDDD", Subtext: "#777777", Muted: "8", TitleFG: "230", TitleBG: "62", Error: "9", Success: "10", Warning: "11", Highlight: "238", Selected: "220"},
	"ansi":             {Accent: "13", AccentDim: "5", Text: "15", Subtext: "7", Muted: "8", TitleFG: "0", TitleBG: "4", Error: "9", Success: "10", Warning: "11", Highlight: "8", Selected: "3"},
	"catppuccin-mocha": {Accent: "#cba6f7", AccentDim: "#b4befe", Text: "#cdd6f4", Subtext: "#a6adc8", Muted: "#6c7086", TitleFG: "#1e1e2e", TitleBG: "#cba6f7", Error: "#f38ba8", Success: "#a6e3a1", Warning: "#f9e2af", Highlight: "#45475a", Selected: "#f9e2af"},
	"catppuccin-latte": {Accent: "#8839ef", AccentDim: "#7287fd", Text: "#4c4f69", Subtext: "#6c6f85", Muted: "#9ca0b0", TitleFG: "#eff1f5", TitleBG: "#8839ef", Error: "#d20f39", Success: "#40a02b", Warning: "#df8e1d", Highlight: "#bcc0cc", Selected: "#df8e1d"},
	"dracula":          {Accent: "#ff79c6", AccentDim: "#bd93f9", Text: "#f8f8f2", Subtext: "#bfbfbf", Muted: "#6272a4", TitleFG: "#282a36", TitleBG: "#bd93f9", Error: "#ff5555", Success: "#50fa7b", Warning: "#f1fa8c", Highlight: "#44475a", Selected: "#f1fa8c"},
	"nord":             {Accent: "#88c0d0", AccentDim: "#81a1c1", Text: "#eceff4", Subtext: "#d8dee9", Muted: "#616e88", TitleFG: "#eceff4", TitleBG: "#5e81ac", Error: "#bf616a", Success: "#a3be8c", Warning: "#ebcb8b", Highlight: "#434c5e", Selected: "#ebcb8b"},
	"tokyo-night":      {Accent: "#bb9af7", AccentDim: "#7aa2f7", Text: "#c0caf5", Subtext: "#a9b1d6", Muted: "#565f89", TitleFG: "#1a1b26", TitleBG: "#7aa2f7", Error: "#f7768e", Success: "#9ece6a", Warning: "#e0af68", Highlight: "#33467c", Selected: "#e0af68"},
	"gruvbox-dark":     {Accent: "#fabd2f", AccentDim: "#d79921", Text: "#ebdbb2", Subtext: "#bdae93", Muted: "#928374", TitleFG: "#ebdbb2", TitleBG: "#458588", Error: "#fb4934", Success: "#b8bb26", Warning: "#fe8019", Highlight: "#504945", Selected: "#fabd2f"},
	"rose-pine":        {Accent: "#ebbcba", AccentDim: "#c4a7e7", Text: "#e0def4", Subtext: "#908caa", Muted: "#6e6a86", TitleFG: "#191724", TitleBG: "#c4a7e7", Error: "#eb6f92", Success: "#9ccfd8", Warning: "#f6c177", Highlight: "#403d52", Selected: "#f6c177"},
	"solarized-dark":   {Accent: "#268bd2", AccentDim: "#2aa198", Text: "#93a1a1", Subtext: "#839496", Muted: "#586e75", TitleFG: "#fdf6e3", TitleBG: "#268bd2", Error: "#dc322f", Success: "#859900", Warning: "#b58900", Highlight: "#073642", Selected: "#b58900"},
}

func (m Model) palette() palette {
	return palettes[m.config.Theme]
}

func themeColor(value string) color.Color {
	return lipgloss.Color(value)
}
