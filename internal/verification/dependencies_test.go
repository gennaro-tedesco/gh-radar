// Package verification contains compile-time dependency checks for Phase 0.
// It prevents accidental mixing of Bubble Tea v1 and v2 model APIs.
package verification

import (
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/cli/go-gh/v2/pkg/api"
)

type smokeModel struct{}

func (smokeModel) Init() tea.Cmd {
	return nil
}

func (m smokeModel) Update(tea.Msg) (tea.Model, tea.Cmd) {
	return m, nil
}

func (smokeModel) View() tea.View {
	return tea.NewView("")
}

func TestPinnedDependencyAPIsCompile(t *testing.T) {
	var model tea.Model = smokeModel{}
	if model.View().Content != "" {
		t.Fatal("unexpected smoke view content")
	}

	_ = list.New
	_ = lipgloss.NewStyle
	_ = glamour.Render
	_ = huh.NewForm
	_ = api.NewGraphQLClient
}
