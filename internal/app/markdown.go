package app

import (
	"strings"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

type markdownCache struct {
	width int
	light bool
	lines map[string][]string
}

func (c *markdownCache) render(body string, width int, light bool) []string {
	if c == nil {
		return renderMarkdown(body, width, light)
	}
	if c.lines == nil || c.width != width || c.light != light {
		*c = markdownCache{width: width, light: light, lines: make(map[string][]string)}
	}
	if lines, ok := c.lines[body]; ok {
		return lines
	}
	lines := renderMarkdown(body, width, light)
	c.lines[body] = lines
	return lines
}

func renderMarkdown(body string, width int, light bool) []string {
	style := styles.DarkStyleConfig
	if light {
		style = styles.LightStyleConfig
	}
	margin := uint(0)
	style.Document.Margin = &margin
	rendered := ansi.Wrap(body, width, " ")
	renderer, err := glamour.NewTermRenderer(glamour.WithStyles(style), glamour.WithWordWrap(width))
	if err == nil {
		if output, renderErr := renderer.Render(body); renderErr == nil {
			rendered = strings.Trim(output, "\n")
		}
	}
	return strings.Split(rendered, "\n")
}
