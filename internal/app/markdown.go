package app

import (
	"strings"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

type markdownKey struct {
	body  string
	width int
	light bool
}

var markdownCache = map[markdownKey][]string{}

func renderMarkdown(body string, width int, light bool) []string {
	key := markdownKey{body: body, width: width, light: light}
	if lines, ok := markdownCache[key]; ok {
		return lines
	}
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
	lines := strings.Split(rendered, "\n")
	markdownCache[key] = lines
	return lines
}
