// Package app tests reducer navigation, filtering, refresh coalescing, and rendering.
// FEATURE: Application Runtime
package app

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/gennaro-tedesco/gh-radar/internal/config"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
	ghapi "github.com/gennaro-tedesco/gh-radar/internal/github"
	"github.com/gennaro-tedesco/gh-radar/internal/store"
	"github.com/gennaro-tedesco/gh-radar/internal/ui"
)

func TestNumericFilterPrioritizesExactNumbersAcrossRepositories(t *testing.T) {
	model := testModel()
	model.filters[domain.TabMine] = "42"
	keys := model.filtered(domain.TabMine)
	if len(keys) != 3 {
		t.Fatalf("got %d matches", len(keys))
	}
	for _, key := range keys[:2] {
		if model.store.Entities[key].Number != 42 {
			t.Fatal("non-exact number ranked before exact matches")
		}
	}
	if model.store.Entities[keys[2]].Number != 142 {
		t.Fatal("fuzzy numeric match was lost")
	}
}

func TestActivityWindowAndStateFilterAreIndependent(t *testing.T) {
	model := testModel()
	openKey := model.store.Tabs[domain.TabMine][0]
	open := model.store.Entities[openKey]
	open.UpdatedAt = time.Now().Add(-8 * 24 * time.Hour)
	model.store.Entities[openKey] = open
	key := domain.PRKey{Host: "github.com", NodeID: "merged"}
	model.store.Entities[key] = domain.PullRequest{
		Key: key, Repository: "acme/api", Number: 99,
		Title: "Merged", State: domain.StateMerged, UpdatedAt: time.Now(),
	}
	model.store.Tabs[domain.TabMine] = append(model.store.Tabs[domain.TabMine], key)
	if len(model.filtered(domain.TabMine)) != 2 {
		t.Fatal("default open state filter did not hide stale open and recent merged pull requests")
	}
	model.scopes[model.tab] = scopeClosed
	if got := model.filtered(domain.TabMine); !slices.Equal(got, []domain.PRKey{key}) {
		t.Fatalf("closed filter = %v, want only the recent merged pull request", got)
	}
}

func TestDismissedScopeListsAndRestoresDismissedPRs(t *testing.T) {
	model := testModel()
	key := model.store.Tabs[domain.TabMine][0]
	model.store.Dismiss(domain.TabMine, key)
	model.scopes[model.tab] = scopeDismissed
	if got := model.filtered(domain.TabMine); !slices.Equal(got, []domain.PRKey{key}) {
		t.Fatalf("dismissed filter = %v", got)
	}
	updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: 'd', Text: "d"}))
	if updated.(Model).store.DismissedIn[domain.TabMine][key] {
		t.Fatal("d did not restore a dismissed pull request")
	}
	if len(updated.(Model).filtered(domain.TabMine)) != 0 {
		t.Fatal("restored pull request still listed as dismissed")
	}
}

func TestDismissedScopeShowsOnlyThisTabsDismissals(t *testing.T) {
	model := testModel()
	key := model.store.Tabs[domain.TabMine][0]
	model.store.Dismiss(domain.TabReview, key)
	model.scopes[domain.TabMine] = scopeDismissed
	if got := model.filtered(domain.TabMine); len(got) != 0 {
		t.Fatalf("other tab's dismissal listed in My PRs: %v", got)
	}
	model.scopes[domain.TabMine] = scopeOpen
	if !slices.Contains(model.filtered(domain.TabMine), key) {
		t.Fatal("PR dismissed in another tab was hidden in My PRs")
	}
}

func TestTabCountsMatchVisibleLists(t *testing.T) {
	model := testModel()
	if !strings.Contains(model.tabsView(), "my PRs (3)") {
		t.Fatalf("tab does not show visible list count: %q", ansi.Strip(model.tabsView()))
	}
	model.filters[domain.TabMine] = "feature/one"
	if !strings.Contains(model.tabsView(), "my PRs (1)") {
		t.Fatalf("tab count does not follow filter: %q", ansi.Strip(model.tabsView()))
	}
}

func TestPasteAppendsToActiveInput(t *testing.T) {
	model := testModel()
	updated, _ := model.Update(tea.PasteMsg{Content: "feature"})
	if updated.(Model).filters[domain.TabMine] != "" {
		t.Fatal("paste outside an input changed the filter")
	}
	model.mode = modeSearch
	updated, _ = model.Update(tea.PasteMsg{Content: "feature/\none"})
	if got := updated.(Model).filters[domain.TabMine]; got != "feature/ one" {
		t.Fatalf("search filter after paste = %q", got)
	}
	model.mode = modeSettings
	model.settings = ui.NewSettings(model.config, model.width, model.height)
	model.settings.Editing = true
	updated, _ = model.Update(tea.PasteMsg{Content: "^org/"})
	if got := updated.(Model).settings.Input; got != "^org/" {
		t.Fatalf("exclude input after paste = %q", got)
	}
}

func TestSettingsEditorRespondsAndSaves(t *testing.T) {
	model := testModel()
	model.mode = modeSettings
	model.settings = ui.NewSettings(model.config, model.width, model.height)
	updated, _ := model.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	got := updated.(Model)
	if got.settings.Cursor != 1 {
		t.Fatalf("settings cursor = %d", got.settings.Cursor)
	}
	updated, _ = got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	got = updated.(Model)
	if got.settings.History != "720h" {
		t.Fatalf("history = %s", got.settings.History)
	}
	got.settings.Cursor = 4
	updated, _ = got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	got = updated.(Model)
	if got.settings.Theme != "ansi" {
		t.Fatalf("theme = %s", got.settings.Theme)
	}
	updated, _ = got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	updated, _ = updated.(Model).updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	got = updated.(Model)
	if !got.settings.Grouped || !got.settings.Config(got.config).GroupByRepository {
		t.Fatal("group by repository setting did not toggle")
	}
	updated, command := got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if updated.(Model).mode != modeNormal || command == nil {
		t.Fatal("settings were not saved")
	}
}

func TestThemeChangesSemanticPalette(t *testing.T) {
	model := testModel()
	model.config.Theme = "dracula"
	if model.palette().Accent != "#ff79c6" || model.palette().Success != "#50fa7b" {
		t.Fatalf("unexpected Dracula palette: %#v", model.palette())
	}
}

func TestIconModeChangesRenderedLifecycleGlyph(t *testing.T) {
	model := testModel()
	pr := domain.PullRequest{State: domain.StateMerged}
	model.config.IconMode = "nerd"
	nerd := ansi.Strip(model.stateIcon(pr))
	model.config.IconMode = "ascii"
	plain := ansi.Strip(model.stateIcon(pr))
	if nerd == plain || plain != "M" {
		t.Fatalf("icon mode did not change glyph: nerd=%q ascii=%q", nerd, plain)
	}
}

func TestApprovalColorsIconAndBadgeConsistently(t *testing.T) {
	model := testModel()
	now := time.Now()
	approved := domain.PullRequest{State: domain.StateOpen, ReviewSnapshots: []domain.ReviewSnapshot{{Actor: "a", State: "APPROVED", SubmittedAt: now}}}
	plain := domain.PullRequest{State: domain.StateOpen}
	if model.stateIcon(approved) == model.stateIcon(plain) {
		t.Fatalf("approved icon matches unapproved icon")
	}
	if model.stateColor(approved) != themeColor(model.palette().Success) {
		t.Fatalf("approved badge is not success colored")
	}
	if model.stateColor(plain) == themeColor(model.palette().Success) {
		t.Fatalf("unapproved badge is success colored")
	}
	approved.ReviewSnapshots = append(approved.ReviewSnapshots, domain.ReviewSnapshot{Actor: "a", State: "CHANGES_REQUESTED", SubmittedAt: now.Add(time.Minute)})
	if model.stateColor(approved) == themeColor(model.palette().Success) || approved.StatusLabel() == "Open · Approved" {
		t.Fatalf("withdrawn approval still shown as approved")
	}
}

func TestListColumnsAreAbsoluteAndLeaveDescriptionSpace(t *testing.T) {
	comments, checks, updated := listColumns(100)
	if comments != 79 || checks != 86 || updated != 93 {
		t.Fatalf("columns = %d, %d, %d", comments, checks, updated)
	}
	if comments <= 4 || checks-comments < 7 || updated-checks < 7 {
		t.Fatalf("invalid columns = %d, %d, %d", comments, checks, updated)
	}
}

func TestRefreshCoalesces(t *testing.T) {
	model := testModel()
	model.refreshing = true
	if command := model.beginRefresh(); command != nil {
		t.Fatal("in-flight refresh started another command")
	}
	if !model.refreshQueued {
		t.Fatal("manual refresh was not coalesced")
	}
}

func TestFocusTraversalUsesVisiblePanesOnly(t *testing.T) {
	model := testModel()
	model.previewVisible = false
	model.focus = 0
	model.cycleFocus(1)
	if model.focus != 0 {
		t.Fatalf("focus moved to hidden pane: %d", model.focus)
	}
	model.previewVisible = true
	model.cycleFocus(1)
	if model.focus != 1 {
		t.Fatalf("focus = %d, want visible preview", model.focus)
	}
}

func TestArrowsSwitchPRTabsAndTabMovesFocus(t *testing.T) {
	model := testModel()
	model.store.Apply(domain.TabReview, []domain.PullRequest{model.store.Entities[model.store.Tabs[domain.TabMine][0]]}, 1, false, time.Now())
	updated, _ := model.updateNormal(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	got := updated.(Model)
	if got.tab != domain.TabMine || got.focus != 1 {
		t.Fatalf("tab = %v focus = %d, want My PRs with preview focused", got.tab, got.focus)
	}
	updated, _ = got.updateNormal(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	got = updated.(Model)
	if got.tab != domain.TabMine || got.previewSection != 1 {
		t.Fatalf("tab = %v section = %d, want My PRs with Checks section", got.tab, got.previewSection)
	}
	updated, _ = got.updateNormal(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab, Mod: tea.ModShift}))
	got = updated.(Model)
	if got.focus != 0 {
		t.Fatalf("shift+tab focus = %d, want PR list", got.focus)
	}
	updated, _ = got.updateNormal(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	if updated.(Model).tab != domain.TabReview {
		t.Fatalf("tab = %v, want review requested", updated.(Model).tab)
	}
}

func TestEmptyTabsAreSkipped(t *testing.T) {
	model := testModel()
	updated, _ := model.updateNormal(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	if got := updated.(Model).tab; got != domain.TabMine {
		t.Fatalf("right with empty tabs moved to %v", got)
	}
	updated, _ = model.updateNormal(key("2"))
	if got := updated.(Model).tab; got != domain.TabMine {
		t.Fatalf("number key selected empty tab %v", got)
	}
	model.store.Apply(domain.TabMentions, []domain.PullRequest{model.store.Entities[model.store.Tabs[domain.TabMine][0]]}, 1, false, time.Now())
	updated, _ = model.updateNormal(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	if got := updated.(Model).tab; got != domain.TabMentions {
		t.Fatalf("right did not skip empty review tab, got %v", got)
	}
	updated, _ = updated.(Model).updateNormal(tea.KeyPressMsg(tea.Key{Code: tea.KeyLeft}))
	if got := updated.(Model).tab; got != domain.TabMine {
		t.Fatalf("left did not skip empty review tab, got %v", got)
	}
	model.filters[domain.TabMentions] = "no-match"
	updated, _ = model.updateNormal(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	if got := updated.(Model).tab; got != domain.TabMentions {
		t.Fatalf("search filter disabled tab, got %v", got)
	}
}

func TestPreviewSectionsAndScrolling(t *testing.T) {
	model := testModel()
	key := model.filtered(model.tab)[0]
	pr := model.store.Entities[key]
	for index := 0; index < 60; index++ {
		pr.CheckSnapshots = append(pr.CheckSnapshots, domain.CheckSnapshot{
			ID: fmt.Sprintf("c%02d", index), Name: fmt.Sprintf("check-%02d", index), Status: "COMPLETED", Conclusion: "NEUTRAL",
		})
	}
	pr.CheckSnapshots = append(pr.CheckSnapshots, domain.CheckSnapshot{ID: "bad", Name: "broken-build", Status: "COMPLETED", Conclusion: "FAILURE"})
	pr.CommentSnapshots = []domain.CommentSnapshot{{ID: "c1", Actor: "reviewer", Body: "Looks good to me", UpdatedAt: time.Now()}}
	model.store.Entities[key] = pr
	model.store.SetDescriptions(map[domain.PRKey]string{key: "This PR bumps the version."})
	model.focus = 1

	view := ansi.Strip(model.View().Content)
	for _, want := range []string{"Status", "Author", "Branch", "main ← feature/one", "This PR bumps the version.", "Checks (61)", "Activity (1)"} {
		if !strings.Contains(view, want) {
			t.Fatalf("overview missing %q:\n%s", want, view)
		}
	}

	updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	model = updated.(Model)
	view = ansi.Strip(model.View().Content)
	if !strings.Contains(view, "✗ broken-build") || !strings.Contains(view, "more lines") {
		t.Fatalf("checks section should list failures first and show overflow:\n%s", view)
	}
	if strings.Contains(view, "check-59") {
		t.Fatal("last check visible before scrolling")
	}
	updated, _ = model.Update(tea.KeyPressMsg(tea.Key{Code: 'G', Text: "G"}))
	model = updated.(Model)
	view = ansi.Strip(model.View().Content)
	if !strings.Contains(view, "check-59") || model.selected[model.tab] != 0 {
		t.Fatalf("G did not scroll preview to bottom (selection %d):\n%s", model.selected[model.tab], view)
	}

	updated, _ = model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	view = ansi.Strip(updated.(Model).View().Content)
	if !strings.Contains(view, "@reviewer commented") || !strings.Contains(view, "Looks good to me") {
		t.Fatalf("activity section missing comment:\n%s", view)
	}

	model.previewSection = 0
	lines := strings.Split(ansi.Strip(model.View().Content), "\n")
	leftWidth, _, _, _ := model.paneSizes()
	for y, line := range lines {
		runes := []rune(line)
		if len(runes) <= leftWidth {
			continue
		}
		right := string(runes[leftWidth:])
		if offset := strings.Index(right, "Checks (61)"); offset >= 0 {
			x := leftWidth + len([]rune(right[:offset]))
			updated, _ = model.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
			if updated.(Model).previewSection != 1 {
				t.Fatalf("clicking Checks label selected section %d", updated.(Model).previewSection)
			}
			return
		}
	}
	t.Fatal("Checks label not found")
}

func TestViewUsesAlternateScreen(t *testing.T) {
	model := testModel()
	if !model.View().AltScreen {
		t.Fatal("dashboard did not request alternate-screen mode")
	}
}

func TestAcknowledgeAllRequiresConfirmation(t *testing.T) {
	model := testModel()
	model.store.Activities = []domain.Activity{{ID: "one"}}
	updated, _ := model.updateNormal(tea.KeyPressMsg(tea.Key{Code: 'A', Text: "A"}))
	pending := updated.(Model)
	if pending.mode != modeConfirmAll || pending.store.Activities[0].Read {
		t.Fatal("activity was acknowledged without confirmation")
	}
	confirmed, _ := pending.Update(tea.KeyPressMsg(tea.Key{Code: 'y', Text: "y"}))
	if !confirmed.(Model).store.Activities[0].Read {
		t.Fatal("confirmation did not acknowledge activity")
	}
}

func TestRefreshKeepsSelectionByNodeID(t *testing.T) {
	model := testModel()
	model.selected[domain.TabMine] = 1
	selected, _ := model.selectedPR()
	first := model.store.Entities[model.store.Tabs[domain.TabMine][0]]
	discovery := ghapi.TabDiscovery{Items: []domain.PullRequest{selected, first}, Total: 2}
	model.refreshing = true
	model.generation = 3
	model.refreshOrder = []domain.Tab{domain.TabMine}
	updated, _ := model.Update(refreshTabResultMsg{generation: 3, tab: domain.TabMine, result: discovery})
	got := updated.(Model)
	pr, ok := got.selectedPR()
	if !ok || pr.Key != selected.Key {
		t.Fatalf("selection changed to %#v", pr.Key)
	}
}

func TestRefreshRendersCurrentTabBeforeRemainingTabs(t *testing.T) {
	model := Model{
		config:       config.Default(),
		store:        store.New(domain.Account{Host: "github.com", Login: "me"}),
		tab:          domain.TabMine,
		refreshing:   true,
		generation:   1,
		refreshOrder: []domain.Tab{domain.TabMine, domain.TabReview},
	}
	pr := domain.PullRequest{
		Key:        domain.PRKey{Host: "github.com", NodeID: "one"},
		Repository: "acme/api", Number: 1, Title: "Visible immediately",
		State: domain.StateOpen, UpdatedAt: time.Now(),
	}
	updated, command := model.Update(refreshTabResultMsg{
		generation: 1,
		tab:        domain.TabMine,
		state:      "is:open",
		result:     ghapi.TabDiscovery{Items: []domain.PullRequest{pr}, Total: 1},
	})
	got := updated.(Model)
	if command == nil {
		t.Fatal("remaining tab refresh was not scheduled")
	}
	if len(got.filtered(domain.TabMine)) != 1 {
		t.Fatal("current tab result was not rendered immediately")
	}
	if !got.refreshing || got.store.Baseline {
		t.Fatal("initial baseline completed before all tabs loaded")
	}
}

func TestMouseSelectsRowsAndTabs(t *testing.T) {
	model := testModel()
	model.store.Apply(domain.TabReview, []domain.PullRequest{model.store.Entities[model.store.Tabs[domain.TabMine][0]]}, 1, false, time.Now())
	if model.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("mouse mode not enabled")
	}
	lines := strings.Split(ansi.Strip(model.View().Content), "\n")
	target := -1
	for y, line := range lines {
		if strings.Contains(line, "Three") {
			target = y
			break
		}
	}
	keys := model.filtered(model.tab)
	want := -1
	for index, key := range keys {
		if model.store.Entities[key].Title == "Three" {
			want = index
		}
	}
	updated, _ := model.Update(tea.MouseClickMsg(tea.Mouse{X: 5, Y: target, Button: tea.MouseLeft}))
	if got := updated.(Model).selected[model.tab]; got != want {
		t.Fatalf("clicked row selected %d, want %d", got, want)
	}
	updated, _ = model.Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelDown}))
	if got := updated.(Model).selected[model.tab]; got != 1 {
		t.Fatalf("wheel selected %d, want 1", got)
	}
	tabX := strings.Index(lines[0], tabLabel(domain.TabReview))
	updated, _ = model.Update(tea.MouseClickMsg(tea.Mouse{X: tabX, Y: 0, Button: tea.MouseLeft}))
	if got := updated.(Model).tab; got != domain.TabReview {
		t.Fatalf("clicked tab = %v, want review", got)
	}
}

func TestMouseControlsSettings(t *testing.T) {
	model := testModel()
	model.mode = modeSettings
	model.settings = ui.NewSettings(model.config, model.width, model.height)
	lines := strings.Split(ansi.Strip(model.View().Content), "\n")
	themeY := -1
	for y, line := range lines {
		if strings.Contains(line, "Color scheme") {
			themeY = y
		}
	}
	updated, _ := model.Update(tea.MouseClickMsg(tea.Mouse{X: 3, Y: themeY, Button: tea.MouseLeft}))
	got := updated.(Model)
	if got.settings.Cursor != 4 {
		t.Fatalf("settings cursor = %d, want 4", got.settings.Cursor)
	}
	updated, _ = got.Update(tea.MouseClickMsg(tea.Mouse{X: 3, Y: themeY, Button: tea.MouseLeft}))
	if updated.(Model).settings.Theme == model.config.Theme {
		t.Fatal("clicking the selected setting did not change its value")
	}
	updated, _ = got.Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelUp}))
	if updated.(Model).settings.Cursor != 3 {
		t.Fatal("wheel did not move settings cursor")
	}
}

func TestMouseSelectsAndEditsExcludeSetting(t *testing.T) {
	model := testModel()
	model.mode = modeSettings
	model.settings = ui.NewSettings(model.config, model.width, model.height)
	excludeY := -1
	for y, line := range strings.Split(ansi.Strip(model.View().Content), "\n") {
		if strings.Contains(line, "Exclude") {
			excludeY = y
		}
	}
	click := tea.MouseClickMsg(tea.Mouse{X: 3, Y: excludeY, Button: tea.MouseLeft})
	updated, _ := model.Update(click)
	got := updated.(Model)
	if got.settings.Cursor != 6 {
		t.Fatalf("settings cursor = %d, want 6", got.settings.Cursor)
	}
	updated, _ = got.Update(click)
	if !updated.(Model).settings.Editing {
		t.Fatal("clicking the selected Exclude setting did not open the input")
	}
}

func TestQuestionMarkTogglesSettings(t *testing.T) {
	model := testModel()
	question := tea.KeyPressMsg(tea.Key{Code: '?', Text: "?"})
	updated, _ := model.Update(question)
	if updated.(Model).mode != modeSettings {
		t.Fatal("? did not open settings")
	}
	updated, _ = updated.(Model).Update(question)
	if got := updated.(Model); got.mode != modeNormal || got.settings != nil {
		t.Fatal("? did not close settings")
	}
}

func TestSettingsTabsScrollInsideTerminal(t *testing.T) {
	model := testModel()
	model.height = 12
	model.mode = modeSettings
	model.settings = ui.NewSettings(model.config, model.width, model.height)
	updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: '3', Text: "3"}))
	got := updated.(Model)
	view := ansi.Strip(got.View().Content)
	if got.settings.Tab != 2 || !strings.Contains(view, "Tabs") || strings.Contains(view, "new commit") {
		t.Fatalf("keys tab not shown from the top:\n%s", view)
	}
	if lines := strings.Count(view, "\n") + 1; lines > model.height {
		t.Fatalf("settings view has %d lines, terminal has %d", lines, model.height)
	}
	updated, _ = got.Update(tea.KeyPressMsg(tea.Key{Code: 'G', Text: "G"}))
	if view := ansi.Strip(updated.(Model).View().Content); !strings.Contains(view, "new commit") {
		t.Fatalf("G did not scroll to the last key line:\n%s", view)
	}
	updated, _ = updated.(Model).Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelUp}))
	if view := ansi.Strip(updated.(Model).View().Content); strings.Contains(view, "new commit") {
		t.Fatal("wheel did not scroll keys up")
	}
	tabX := strings.Index(strings.Split(ansi.Strip(got.View().Content), "\n")[0], "Account")
	updated, _ = updated.(Model).Update(tea.MouseClickMsg(tea.Mouse{X: tabX, Y: 0, Button: tea.MouseLeft}))
	if updated.(Model).settings.Tab != 1 {
		t.Fatal("clicking Account did not switch tab")
	}
	updated, _ = updated.(Model).Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
	if updated.(Model).settings.Tab != 2 {
		t.Fatal("right arrow did not move to the next settings tab")
	}
}

func TestPRRowAlignsCursorAndValuesOnMiddleLine(t *testing.T) {
	model := testModel()
	lines := strings.Split(ansi.Strip(model.listView(40, 80)), "\n")
	if len(lines) < 3 {
		t.Fatalf("rendered %d lines", len(lines))
	}
	first, second, third := lines[0], lines[1], lines[2]
	if strings.Contains(first, "▶") || !strings.HasPrefix(second, "▶") || strings.Contains(third, "▶") {
		t.Fatalf("cursor not on middle line:\n%s\n%s\n%s", first, second, third)
	}
	if !strings.Contains(third, "main ← feature/") {
		t.Fatalf("branch line missing: %q", third)
	}
	if !strings.Contains(second, "0s") || strings.Contains(first, "0s") {
		t.Fatalf("column values not on middle line:\n%s\n%s", first, second)
	}
	if strings.TrimSpace(lines[3]) != "" || !strings.Contains(lines[4], "#") {
		t.Fatalf("PRs not spaced by a blank line:\n%q\n%q", lines[3], lines[4])
	}
}

func TestToggleRepositoryGroupingAppliesToEveryTab(t *testing.T) {
	model := testModel()
	extra := domain.PullRequest{
		Key: domain.PRKey{Host: "github.com", NodeID: "four"}, Repository: "acme/api",
		Number: 43, Title: "Four", HeadBranch: "feature/four", BaseBranch: "main",
		State: domain.StateOpen, UpdatedAt: time.Now(),
	}
	model.store.Entities[extra.Key] = extra
	model.store.Tabs[domain.TabMine] = append(model.store.Tabs[domain.TabMine], extra.Key)
	model.store.Tabs[domain.TabReview] = model.store.Tabs[domain.TabMine]
	model.store.Tabs[domain.TabMentions] = model.store.Tabs[domain.TabMine]

	updated, _ := model.Update(key("b"))
	model = updated.(Model)
	if !model.groupByRepository {
		t.Fatal("b did not enable repository grouping")
	}
	for tab := domain.Tab(0); tab < domain.TabCount; tab++ {
		model.tab = tab
		list := ansi.Strip(model.listView(40, 80))
		if !slices.Contains(strings.Split(list, "\n"), fitLine("acme/api", 80)) || !strings.Contains(list, "├─") || !strings.Contains(list, "└─") ||
			!strings.Contains(list, "#42") || !strings.Contains(list, "#43") || strings.Contains(list, "acme/api #") {
			t.Fatalf("tab %s did not render grouped repository rows:\n%s", tab, list)
		}
	}

	updated, _ = model.Update(key("b"))
	if updated.(Model).groupByRepository {
		t.Fatal("b did not disable repository grouping")
	}
}

func TestGroupingRendersPRsAsTreeChildren(t *testing.T) {
	model := testModel()
	updated, _ := model.Update(key("b"))
	lines := strings.Split(ansi.Strip(updated.(Model).listView(40, 80)), "\n")
	if len(lines) < prRowHeight {
		t.Fatalf("unexpected list size: %d", len(lines))
	}
	if !strings.HasPrefix(lines[1], " │") || strings.Contains(lines[1], "/") || !strings.HasPrefix(lines[2], "▶└─") {
		t.Fatalf("grouped PR not rendered as tree child:\n%s", strings.Join(lines, "\n"))
	}
	if strings.Contains(lines[3], "─") || strings.TrimSpace(lines[4]) != "" || strings.TrimSpace(lines[5]) != "other/api" {
		t.Fatalf("grouped PR still rendered with separator:\n%s", strings.Join(lines, "\n"))
	}
	t.Logf("\n%s", strings.Join(lines, "\n"))
}

func TestRepositoryNameColorMatchesAcrossGrouping(t *testing.T) {
	model := testModel()
	want := ansi.Style{}.ForegroundColor(themeColor(model.palette().Accent)).String()
	want = strings.TrimSuffix(strings.TrimPrefix(want, "\x1b["), "m")
	for _, grouped := range []bool{false, true} {
		model.groupByRepository = grouped
		list := model.listView(40, 80)
		before, _, found := strings.Cut(list, "other/api")
		if !found || !strings.Contains(before[strings.LastIndex(before, "\x1b["):], want) {
			t.Fatalf("grouped=%t repository name does not use the accent color:\n%q", grouped, list)
		}
	}
}

func TestGroupedNavigationMovesBetweenPullRequests(t *testing.T) {
	model := testModel()
	first := model.store.Tabs[domain.TabMine][0]
	nextRepository := model.store.Tabs[domain.TabMine][1]
	second := domain.PullRequest{
		Key: domain.PRKey{Host: "github.com", NodeID: "four"}, Repository: "acme/api",
		Number: 43, Title: "Four", HeadBranch: "feature/four", BaseBranch: "main",
		State: domain.StateOpen, UpdatedAt: time.Now(),
	}
	model.store.Entities[second.Key] = second
	model.store.Tabs[domain.TabMine] = []domain.PRKey{first, nextRepository, second.Key}

	updated, _ := model.Update(key("b"))
	updated, _ = updated.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	pr, ok := updated.(Model).selectedPR()
	if !ok || pr.Key != second.Key {
		t.Fatalf("Down selected %#v, want %#v", pr.Key, second.Key)
	}
	updated, _ = updated.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	pr, ok = updated.(Model).selectedPR()
	if !ok || pr.Key != nextRepository {
		t.Fatalf("second Down selected %#v, want %#v", pr.Key, nextRepository)
	}
}

func TestPageKeysMoveBetweenRepositoryGroups(t *testing.T) {
	model := testModel()
	first := model.store.Tabs[domain.TabMine][0]
	nextRepository := model.store.Tabs[domain.TabMine][1]
	second := domain.PullRequest{
		Key: domain.PRKey{Host: "github.com", NodeID: "four"}, Repository: "acme/api",
		Number: 43, Title: "Four", HeadBranch: "feature/four", BaseBranch: "main",
		State: domain.StateOpen, UpdatedAt: time.Now(),
	}
	model.store.Entities[second.Key] = second
	model.store.Tabs[domain.TabMine] = []domain.PRKey{first, nextRepository, second.Key}

	selectedKey := func(current tea.Model) domain.PRKey {
		pr, _ := current.(Model).selectedPR()
		return pr.Key
	}
	pageDown := tea.KeyPressMsg(tea.Key{Code: tea.KeyPgDown})
	pageUp := tea.KeyPressMsg(tea.Key{Code: tea.KeyPgUp})

	updated, _ := model.Update(key("b"))
	updated, _ = updated.Update(pageDown)
	if got := selectedKey(updated); got != nextRepository {
		t.Fatalf("PageDown selected %#v, want first PR of next group %#v", got, nextRepository)
	}
	updated, _ = updated.Update(pageDown)
	if got := selectedKey(updated); got != nextRepository {
		t.Fatalf("PageDown past last group selected %#v, want %#v", got, nextRepository)
	}
	updated, _ = updated.Update(pageUp)
	if got := selectedKey(updated); got != first {
		t.Fatalf("PageUp selected %#v, want first PR of previous group %#v", got, first)
	}
	updated, _ = updated.Update(pageUp)
	if got := selectedKey(updated); got != first {
		t.Fatalf("PageUp past first group selected %#v, want %#v", got, first)
	}

	ungrouped, _ := model.Update(pageDown)
	if got := selectedKey(ungrouped); got != first {
		t.Fatalf("PageDown without grouping selected %#v, want unchanged %#v", got, first)
	}
}

func TestUnreadCommentShowsDotAndHighlightsCommentColumn(t *testing.T) {
	model := testModel()
	key := model.filtered(model.tab)[0]
	pr := model.store.Entities[key]
	pr.ConversationComments = 3
	model.store.Entities[key] = pr
	model.store.Activities = []domain.Activity{{ID: "c", PR: key, Kind: domain.ActivityComment, DetectedAt: time.Now()}}
	lines := strings.Split(model.listView(40, 80), "\n")
	if !strings.Contains(ansi.Strip(lines[1]), "●") || strings.Contains(ansi.Strip(lines[1]), "*") {
		t.Fatalf("unread dot missing on middle line: %q", ansi.Strip(lines[1]))
	}
	accent := lipgloss.NewStyle().Foreground(themeColor(model.palette().Accent)).Bold(true).Render("3")
	if !strings.Contains(lines[1], accent) {
		t.Fatalf("comment count not highlighted with accent: %q", lines[1])
	}
}

func TestDiscoveryActivityDoesNotMarkPRUnread(t *testing.T) {
	model := testModel()
	key := model.store.Tabs[domain.TabMine][0]
	model.store.Activities = []domain.Activity{{
		ID: "discovery", PR: key, Kind: domain.ActivityNewPR, DetectedAt: time.Now(),
	}}

	latest, kinds := model.unreadActivity(key)
	if latest != "" || len(kinds) != 0 {
		t.Fatalf("discovery activity marked PR unread: latest=%q kinds=%#v", latest, kinds)
	}
}

func TestAuthorHiddenOnlyInMyPRs(t *testing.T) {
	model := testModel()
	for key, pr := range model.store.Entities {
		pr.Author = "someone"
		model.store.Entities[key] = pr
	}
	model.store.Tabs[domain.TabReview] = model.store.Tabs[domain.TabMine]
	if strings.Contains(ansi.Strip(model.listView(40, 80)), "@someone") {
		t.Fatal("author shown in My PRs")
	}
	model.tab = domain.TabReview
	if !strings.Contains(ansi.Strip(model.listView(40, 80)), "@someone") {
		t.Fatal("author missing outside My PRs")
	}
}

func TestGGAndGJumpToTopAndBottom(t *testing.T) {
	model := testModel()
	g := tea.KeyPressMsg(tea.Key{Code: 'g', Text: "g"})
	shiftG := tea.KeyPressMsg(tea.Key{Code: 'G', Text: "G"})
	last := len(model.filtered(model.tab)) - 1

	updated, _ := model.Update(shiftG)
	model = updated.(Model)
	if model.selected[model.tab] != last {
		t.Fatalf("G selected %d, want %d", model.selected[model.tab], last)
	}
	updated, _ = model.Update(g)
	model = updated.(Model)
	if model.selected[model.tab] != last {
		t.Fatal("single g moved the selection")
	}
	updated, _ = model.Update(g)
	model = updated.(Model)
	if model.selected[model.tab] != 0 {
		t.Fatalf("gg selected %d, want 0", model.selected[model.tab])
	}

	updated, _ = model.Update(shiftG)
	model = updated.(Model)
	updated, _ = model.Update(g)
	updated, _ = updated.(Model).Update(tea.KeyPressMsg(tea.Key{Code: 'k', Text: "k"}))
	updated, _ = updated.(Model).Update(g)
	if got := updated.(Model).selected[model.tab]; got != last-1 {
		t.Fatalf("g k g jumped to %d, want %d", got, last-1)
	}

	model.mode = modeSettings
	model.settings = ui.NewSettings(model.config, model.width, model.height)
	updated, _ = model.Update(shiftG)
	if updated.(Model).settings.Cursor != 6 {
		t.Fatal("G did not move settings cursor to bottom")
	}
	updated, _ = updated.(Model).Update(g)
	updated, _ = updated.(Model).Update(g)
	if updated.(Model).settings.Cursor != 0 {
		t.Fatal("gg did not move settings cursor to top")
	}
}

func TestFocusLineShowsActivePane(t *testing.T) {
	model := testModel()
	leftWidth, previewWidth, gutterWidth, _ := model.paneSizes()
	focusLine := func(m Model) string {
		lines := strings.Split(m.View().Content, "\n")
		return ansi.Strip(lines[len(lines)-2])
	}
	left := strings.Repeat("─", leftWidth) + strings.Repeat(" ", gutterWidth+previewWidth)
	if focusLine(model) != left {
		t.Fatalf("focus line = %q, want left pane highlighted", focusLine(model))
	}
	updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	right := strings.Repeat(" ", leftWidth+gutterWidth) + strings.Repeat("─", previewWidth)
	if focusLine(updated.(Model)) != right {
		t.Fatalf("focus line = %q, want preview pane highlighted", focusLine(updated.(Model)))
	}
	if strings.Contains(ansi.Strip(model.View().Content), "╭ Preview") {
		t.Fatal("preview border still rendered")
	}
}

func TestPreviewActivityListsOnlyCommentsApprovalsAndClosing(t *testing.T) {
	model := testModel()
	key := model.filtered(model.tab)[0]
	pr := model.store.Entities[key]
	closedAt := time.Now().Add(-time.Minute)
	pr.State, pr.ClosedAt, pr.ClosedBy = domain.StateClosed, &closedAt, "closer"
	pr.CommentSnapshots = []domain.CommentSnapshot{{ID: "c1", Actor: "talker", UpdatedAt: time.Now().Add(-time.Hour)}}
	pr.ReviewSnapshots = []domain.ReviewSnapshot{
		{ID: "r1", Actor: "approver", State: "APPROVED", SubmittedAt: time.Now().Add(-2 * time.Hour)},
		{ID: "r2", Actor: "nitpicker", State: "CHANGES_REQUESTED", SubmittedAt: time.Now().Add(-3 * time.Hour)},
	}
	model.store.Entities[key] = pr
	model.scopes[model.tab] = scopeClosed
	model.store.Activities = []domain.Activity{{ID: "n", PR: key, Kind: domain.ActivityNewPR, Summary: "New pull request discovered", DetectedAt: time.Now()}}
	model.previewSection = 2

	lines := model.previewActivity(pr, 60)
	text := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{"@closer closed this", "@talker commented", "@approver approved"} {
		if !strings.Contains(text, want) {
			t.Fatalf("activity missing %q:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"discovered", "nitpicker"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("activity should not contain %q:\n%s", unwanted, text)
		}
	}
	if !strings.HasPrefix(strings.TrimSpace(text), "@closer closed this") {
		t.Fatalf("entries not newest first:\n%s", text)
	}
}

func TestActivityNextPreviousCommentKeys(t *testing.T) {
	model := testModel()
	prKey := model.filtered(model.tab)[0]
	pr := model.store.Entities[prKey]
	long := strings.Repeat("word ", 200)
	pr.CommentSnapshots = []domain.CommentSnapshot{
		{ID: "c1", Actor: "first", Body: long, UpdatedAt: time.Now().Add(-time.Hour)},
		{ID: "c2", Actor: "second", Body: long, UpdatedAt: time.Now().Add(-2 * time.Hour)},
		{ID: "c3", Actor: "third", Body: long, UpdatedAt: time.Now().Add(-3 * time.Hour)},
	}
	model.store.Entities[prKey] = pr
	model.focus, model.previewSection = 1, 2
	width, _ := model.previewSize()
	_, starts := model.activityLayout(pr, width)

	updated, _ := model.Update(key("n"))
	next := updated.(Model)
	if next.mode != modeNormal || next.currentPreviewScroll(prKey) != starts[1] {
		t.Fatalf("n: mode %v scroll %d, want normal mode and scroll %d", next.mode, next.currentPreviewScroll(prKey), starts[1])
	}
	updated, _ = next.Update(key("N"))
	if got := updated.(Model).currentPreviewScroll(prKey); got != starts[0] {
		t.Fatalf("N: scroll %d, want %d", got, starts[0])
	}

	model.focus = 0
	updated, _ = model.Update(key("n"))
	if updated.(Model).mode != modeNotifications {
		t.Fatalf("n with list focused should open notifications")
	}
}

func TestPreviewActivitySeparatesUnreadEventsFromHistory(t *testing.T) {
	model := testModel()
	key := model.store.Tabs[domain.TabMine][0]
	pr := model.store.Entities[key]
	pr.CommentSnapshots = []domain.CommentSnapshot{{
		ID: "comment", Actor: "reviewer", Body: "history", UpdatedAt: time.Now().Add(-time.Hour),
	}}
	model.store.Activities = []domain.Activity{{
		ID: "check", PR: key, Kind: domain.ActivityCheck, Summary: "Checks failing: build", DetectedAt: time.Now(),
	}}

	text := ansi.Strip(strings.Join(model.previewActivity(pr, 60), "\n"))
	for _, want := range []string{"New activity", "Checks failing: build", "────", "History", "@reviewer commented"} {
		if !strings.Contains(text, want) {
			t.Fatalf("activity preview missing %q:\n%s", want, text)
		}
	}

	model.store.TogglePR(key)
	text = ansi.Strip(strings.Join(model.previewActivity(pr, 60), "\n"))
	if strings.Contains(text, "New activity") || strings.Contains(text, "History") || strings.Contains(text, "────") {
		t.Fatalf("read activity still separated from history:\n%s", text)
	}
}

func TestClosedByIsLookedUpOnceWhenPreviewingClosedPR(t *testing.T) {
	model := testModel()
	model.client = &ghapi.Client{}
	model.scopes[model.tab] = scopeClosed
	key := model.store.Tabs[model.tab][0]
	pr := model.store.Entities[key]
	pr.State = domain.StateClosed
	model.store.Entities[key] = pr
	model.store.SetDescriptions(map[domain.PRKey]string{key: ""})
	updated, command := model.Update(tea.KeyPressMsg(tea.Key{Code: 'x', Text: "x"}))
	if command == nil {
		t.Fatal("no lookup requested for closed PR without ClosedBy")
	}
	updated, command = updated.(Model).Update(tea.KeyPressMsg(tea.Key{Code: 'x', Text: "x"}))
	if command != nil {
		t.Fatal("lookup requested twice for the same PR")
	}
	updated, _ = updated.(Model).Update(closedByLoadedMsg{key: key, login: "closer"})
	if got := updated.(Model).store.Entities[key].ClosedBy; got != "closer" {
		t.Fatalf("ClosedBy = %q, want closer", got)
	}
}

func TestTogglingScopeLoadsOnlyCurrentTab(t *testing.T) {
	model := testModel()
	model.refreshing = true
	updated, command := model.Update(tea.KeyPressMsg(tea.Key{Code: 's', Text: "s"}))
	got := updated.(Model)
	if got.scopes[domain.TabMine] != scopeClosed || got.scopes[domain.TabReview] != scopeOpen || got.scopes[domain.TabMentions] != scopeOpen {
		t.Fatalf("scopes = %v", got.scopes)
	}
	if command == nil || got.refreshQueued {
		t.Fatalf("command = %v refresh queued = %v", command != nil, got.refreshQueued)
	}
}

func TestScopeLoadingShowsSpinnerInsteadOfCounts(t *testing.T) {
	model := testModel()
	model.spinner = New(nil, config.Default(), "", true).spinner
	updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: 's', Text: "s"}))
	got := updated.(Model)
	tag := ansi.Strip(got.filterView(120))
	if !got.spinning || !strings.Contains(tag, "Closed |") || strings.Contains(tag, "3/3") {
		t.Fatalf("spinning = %v tag = %q", got.spinning, tag)
	}
	updated, _ = got.Update(scopeLoadedMsg{tab: domain.TabMine, state: "is:open"})
	if !updated.(Model).scopeLoading[domain.TabMine] {
		t.Fatal("stale result cleared loading state")
	}
	updated, _ = updated.(Model).Update(scopeLoadedMsg{tab: domain.TabMine, state: "is:closed", result: ghapi.TabDiscovery{Total: 0}})
	if tag := ansi.Strip(updated.(Model).filterView(120)); !strings.Contains(tag, "Closed 0/0") {
		t.Fatalf("counts not restored: %q", tag)
	}
}

func TestMentionsTotalCountsRetainedPullRequests(t *testing.T) {
	model := testModel()
	model.tab = domain.TabMentions
	now := time.Now()
	open := domain.PullRequest{Key: domain.PRKey{Host: "github.com", NodeID: "open"}, State: domain.StateOpen, UpdatedAt: now}
	closed := domain.PullRequest{Key: domain.PRKey{Host: "github.com", NodeID: "closed"}, State: domain.StateClosed, UpdatedAt: now}
	model.store.Apply(domain.TabMentions, []domain.PullRequest{open, closed}, 2, false, now)
	model.store.Apply(domain.TabMentions, nil, 0, false, now)
	for scope, want := range map[scope]string{scopeOpen: "Open 1/1", scopeClosed: "Closed 1/1"} {
		model.scopes[domain.TabMentions] = scope
		if tag := ansi.Strip(model.filterView(120)); !strings.Contains(tag, want) {
			t.Fatalf("tag = %q, want %q", tag, want)
		}
	}
	model.scopes[domain.TabMentions] = scopeOpen
	model.filters[domain.TabMentions] = "no-match"
	if tag := ansi.Strip(model.filterView(120)); !strings.Contains(tag, "Open 0/1") {
		t.Fatalf("text filter changed the total: %q", tag)
	}
}

func TestScopeResultAppliesOnlyWhenConditionIsCurrent(t *testing.T) {
	model := testModel()
	model.scopes[domain.TabMine] = scopeClosed
	key := domain.PRKey{Host: "github.com", NodeID: "merged"}
	merged := domain.PullRequest{Key: key, Repository: "acme/api", Number: 7, State: domain.StateMerged, UpdatedAt: time.Now()}
	discovery := ghapi.TabDiscovery{Items: []domain.PullRequest{merged}, Total: 1}
	updated, _ := model.Update(scopeLoadedMsg{tab: domain.TabMine, state: "is:open", result: discovery})
	if slices.Contains(updated.(Model).store.Tabs[domain.TabMine], key) {
		t.Fatal("stale open result was applied")
	}
	updated, _ = updated.(Model).Update(scopeLoadedMsg{tab: domain.TabMine, state: "is:closed", result: discovery})
	if !slices.Equal(updated.(Model).filtered(domain.TabMine), []domain.PRKey{key}) {
		t.Fatalf("closed result not applied: %v", updated.(Model).filtered(domain.TabMine))
	}
}

func TestRefreshDropsResultFetchedWithOutdatedCondition(t *testing.T) {
	model := testModel()
	model.client = &ghapi.Client{}
	model.refreshing = true
	model.refreshOrder = []domain.Tab{domain.TabMine, domain.TabReview, domain.TabMentions}
	model.scopes[domain.TabMine] = scopeClosed
	before := model.store.Tabs[domain.TabMine]
	key := domain.PRKey{Host: "github.com", NodeID: "review"}
	review := domain.PullRequest{Key: key, Repository: "acme/api", Number: 8, State: domain.StateOpen, UpdatedAt: time.Now()}
	discovery := ghapi.TabDiscovery{Items: []domain.PullRequest{review}, Total: 1}
	updated, _ := model.Update(refreshTabResultMsg{tab: domain.TabMine, state: "is:open", result: discovery})
	updated, _ = updated.(Model).Update(refreshTabResultMsg{tab: domain.TabReview, state: "is:open", result: discovery})
	got := updated.(Model)
	if !slices.Equal(got.store.Tabs[domain.TabMine], before) {
		t.Fatal("outdated refresh result overwrote current tab")
	}
	if !slices.Equal(got.store.Tabs[domain.TabReview], []domain.PRKey{key}) {
		t.Fatal("refresh result for other tab was not applied")
	}
}

func TestViewHasNoStandaloneNumberColumn(t *testing.T) {
	model := testModel()
	model.width, model.height = 120, 30
	view := ansi.Strip(model.View().Content)
	if strings.Contains(view, "│ # │") || strings.Contains(view, " PR# ") {
		t.Fatal("standalone number column found")
	}
}

func TestDashboardHasNoHeaderAndStaysInsideTerminal(t *testing.T) {
	model := testModel()
	model.width, model.height = 100, 24
	view := strings.TrimSuffix(model.View().Content, "\n")
	if strings.Contains(view, "GitHub Activity") || strings.Contains(view, "@me · github.com") || strings.Contains(view, "github.com") {
		t.Fatal("removed dashboard header is still rendered")
	}
	lines := strings.Split(view, "\n")
	if len(lines) > model.height {
		t.Fatalf("view height = %d, terminal height = %d", len(lines), model.height)
	}
	for index, line := range lines {
		if width := ansi.StringWidth(line); width > model.width {
			t.Fatalf("line %d width = %d, terminal width = %d: %q", index+1, width, model.width, line)
		}
	}
}

func TestHydrationSkipsUnchangedGreenPullRequests(t *testing.T) {
	model := testModel()
	model.refreshOrder = []domain.Tab{domain.TabMine}
	keys := model.store.Tabs[domain.TabMine]
	model.hydrated = make(map[domain.PRKey]hydrationMark)
	for _, key := range keys {
		pr := model.store.Entities[key]
		pr.Checks = domain.CheckSummary{Available: true, Complete: true, Passed: 1}
		model.store.Entities[key] = pr
		model.hydrated[key] = hydrationMark{updatedAt: pr.UpdatedAt, headOID: pr.HeadOID}
	}
	pending := model.store.Entities[keys[1]]
	pending.Checks.Pending = 1
	model.store.Entities[keys[1]] = pending
	changed := model.store.Entities[keys[2]]
	changed.UpdatedAt = changed.UpdatedAt.Add(time.Minute)
	model.store.Entities[keys[2]] = changed

	model.beginHydration()
	if len(model.hydrationQueue) != 1 || !slices.Equal(model.hydrationQueue[0], []string{keys[1].NodeID, keys[2].NodeID}) {
		t.Fatalf("hydration queue = %v, want only the pending and the changed PR", model.hydrationQueue)
	}
}

func TestHydrationSkipsUnchangedCompletedFailedPullRequests(t *testing.T) {
	model := testModel()
	model.refreshOrder = []domain.Tab{domain.TabMine}
	model.hydrated = make(map[domain.PRKey]hydrationMark)
	for _, key := range model.store.Tabs[domain.TabMine] {
		pr := model.store.Entities[key]
		pr.Checks = domain.CheckSummary{Available: true, Complete: true, Failed: 1}
		model.store.Entities[key] = pr
		model.hydrated[key] = hydrationMark{updatedAt: pr.UpdatedAt, headOID: pr.HeadOID}
	}
	model.beginHydration()
	if len(model.hydrationQueue) != 0 {
		t.Fatalf("hydration queue = %v, want none for unchanged completed failures", model.hydrationQueue)
	}
}

func TestCacheLoadSurfacesOnlyNonIgnorableErrors(t *testing.T) {
	model := testModel()
	updated, _ := model.Update(cacheLoadedMsg{err: os.ErrNotExist})
	if updated.(Model).lastError != nil {
		t.Fatal("missing cache reported as error")
	}
	updated, _ = model.Update(cacheLoadedMsg{err: errors.New("cache account mismatch")})
	if updated.(Model).lastError != nil {
		t.Fatal("account mismatch reported as error")
	}
	corrupt := errors.New("invalid character")
	updated, _ = model.Update(cacheLoadedMsg{err: corrupt})
	if updated.(Model).lastError != corrupt {
		t.Fatal("corrupt cache error not surfaced")
	}
}

func TestFailedClosedByLookupRetriesAfterRefresh(t *testing.T) {
	model := testModel()
	model.client = &ghapi.Client{}
	key := model.filtered(model.tab)[0]
	model.closedByRequested = map[domain.PRKey]bool{key: true}
	model.beginRefresh()
	if model.closedByRequested[key] {
		t.Fatal("closed-by lookup still marked requested after refresh")
	}
}

func TestHydrationStoresDescriptionsAndSkipsRefetch(t *testing.T) {
	model := testModel()
	model.client = &ghapi.Client{}
	model.generation = 1
	model.refreshBaseline = true
	key := model.store.Tabs[domain.TabMine][0]
	item := model.store.Entities[key]
	updated, _ := model.Update(detailLoadedMsg{generation: 1, items: []domain.PullRequest{item}, bodies: map[string]string{key.NodeID: "fresh body"}})
	model = updated.(Model)
	if model.store.Descriptions[key] != "fresh body" {
		t.Fatal("hydrated body not stored as description")
	}
	if model.needsHydration(model.store.Entities[key]) {
		t.Fatal("hydrated PR still considered stale")
	}
	if model.requestDescriptions([]domain.PRKey{key}) != nil {
		t.Fatal("loaded description requested again")
	}
}

func TestOrganizationsLoadOnlyWhenSettingsOpen(t *testing.T) {
	model := testModel()
	model.client = &ghapi.Client{}
	updated, _ := model.Update(identityLoadedMsg{account: model.store.Account})
	model = updated.(Model)
	if model.orgsRequested {
		t.Fatal("organizations requested at startup")
	}
	updated, command := model.Update(key("?"))
	model = updated.(Model)
	if !model.orgsRequested || command == nil {
		t.Fatal("organizations not requested when opening settings")
	}
	if model.requestOrganizations() != nil {
		t.Fatal("organizations requested twice")
	}
}

func TestCacheSavedOnceWhenCycleIsIdle(t *testing.T) {
	model := testModel()
	model.cachePath = t.TempDir() + "/state.json"
	model.refreshing = true
	key := model.store.Tabs[domain.TabMine][0]
	updated, _ := model.Update(descriptionsLoadedMsg{keys: []domain.PRKey{key}, bodies: map[string]string{key.NodeID: "body"}})
	model = updated.(Model)
	if !model.cacheDirty {
		t.Fatal("cache saved while refresh still running")
	}
	model.refreshing = false
	updated, _ = model.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	model = updated.(Model)
	if model.cacheDirty {
		t.Fatal("cache not saved once the cycle became idle")
	}
}

func TestMarkdownCacheKeepsOnlyCurrentWidth(t *testing.T) {
	cache := &markdownCache{}
	cache.render("first", 40, false)
	cache.render("second", 40, false)
	cache.render("first", 50, false)
	if len(cache.lines) != 1 || cache.width != 50 {
		t.Fatalf("cache holds %d entries for width %d, want 1 for width 50", len(cache.lines), cache.width)
	}
}

func TestDismissHidesSelectedPullRequest(t *testing.T) {
	m := testModel()
	m.selected[domain.TabMine] = 0
	first := m.filtered(domain.TabMine)[0]
	next, _ := m.updateNormal(key("d"))
	m = next.(Model)
	keys := m.filtered(domain.TabMine)
	if len(keys) != 2 {
		t.Fatalf("expected 2 visible PRs, got %d", len(keys))
	}
	for _, candidate := range keys {
		if candidate == first {
			t.Fatal("dismissed PR is still listed")
		}
	}
	if _, ok := m.selectedPR(); !ok {
		t.Fatal("selection is invalid after dismissal")
	}
	if !strings.Contains(m.footerView(), "Dismissed acme/api#42") {
		t.Fatalf("snackbar missing from footer: %q", m.footerView())
	}
	stale, _ := m.update(snackbarExpiredMsg{generation: m.snackbarGeneration - 1})
	if stale.(Model).snackbar == "" {
		t.Fatal("stale expiry cleared the snackbar")
	}
	expired, _ := m.update(snackbarExpiredMsg{generation: m.snackbarGeneration})
	if expired.(Model).snackbar != "" || !strings.Contains(expired.(Model).footerView(), "settings") {
		t.Fatal("snackbar did not expire back to the legend")
	}
}

func TestErrorShowsInFooterSnackbar(t *testing.T) {
	m := testModel()
	m.mode = modeRepos
	updated, command := m.update(repositoriesLoadedMsg{err: errors.New("context deadline exceeded")})
	m = updated.(Model)
	if command == nil || !m.snackbarError {
		t.Fatal("error did not schedule an error snackbar")
	}
	if !strings.Contains(m.footerView(), "Repositories could not be loaded: context deadline exceeded") {
		t.Fatalf("error missing from footer: %q", m.footerView())
	}
	if strings.Count(ansi.Strip(m.View().Content), "context deadline exceeded") != 1 {
		t.Fatal("raw error rendered outside the footer")
	}
	next, _ := m.updateNormal(key("y"))
	if next.(Model).snackbarError {
		t.Fatal("success snackbar kept the error colour")
	}
}

func TestFirstFailingCheckMatchesFirstFailureShownInChecks(t *testing.T) {
	pr := domain.PullRequest{CheckSnapshots: []domain.CheckSnapshot{
		{Name: "build", Status: "COMPLETED", Conclusion: "SUCCESS", URL: "https://ci/build"},
		{Name: "zeta", Status: "COMPLETED", Conclusion: "FAILURE", URL: "https://ci/zeta"},
		{Name: "alpha", Status: "COMPLETED", Conclusion: "TIMED_OUT", URL: "https://ci/alpha"},
		{Name: "aaa", Status: "COMPLETED", Conclusion: "FAILURE"},
	}}
	check, ok := firstFailingCheck(pr)
	if !ok || check.URL != "https://ci/alpha" {
		t.Fatalf("first failing check = %#v, %v; want alpha", check, ok)
	}
	pr.CheckSnapshots = pr.CheckSnapshots[:1]
	if _, ok := firstFailingCheck(pr); ok {
		t.Fatal("passing checks reported as failing")
	}
}

func TestYankCopiesSelectedPullRequestURL(t *testing.T) {
	m := testModel()
	pr, _ := m.selectedPR()
	next, command := m.updateNormal(key("y"))
	m = next.(Model)
	if command == nil {
		t.Fatal("yank returned no command")
	}
	if !strings.Contains(m.footerView(), "Copied "+pr.URL) {
		t.Fatalf("snackbar missing from footer: %q", m.footerView())
	}
}

func TestRefreshKeyShowsSnackbar(t *testing.T) {
	m := testModel()
	next, command := m.updateNormal(key("r"))
	m = next.(Model)
	if command == nil {
		t.Fatal("refresh returned no command")
	}
	if !strings.Contains(m.footerView(), "Refreshing…") {
		t.Fatalf("refresh snackbar missing from footer: %q", m.footerView())
	}
}

func TestPreviewHeaderShowsDiffSize(t *testing.T) {
	m := testModel()
	pr, _ := m.selectedPR()
	pr.Additions, pr.Deletions, pr.ChangedFiles = 120, 34, 5
	header := ansi.Strip(m.previewHeader(pr, 80))
	if !strings.Contains(header, "Changes  +120 -34 · 5 files") {
		t.Fatalf("diff size missing from header: %q", header)
	}
	pr.ChangedFiles = 1
	if !strings.Contains(ansi.Strip(m.previewHeader(pr, 80)), "· 1 file") {
		t.Fatal("single file is not singular")
	}
}

func testModel() Model {
	account := domain.Account{Host: "github.com", Login: "me"}
	state := store.New(account)
	now := time.Now()
	values := []domain.PullRequest{
		{Key: domain.PRKey{Host: "github.com", NodeID: "one"}, Repository: "acme/api", Number: 42, Title: "One", HeadBranch: "feature/one", BaseBranch: "main", State: domain.StateOpen, UpdatedAt: now},
		{Key: domain.PRKey{Host: "github.com", NodeID: "two"}, Repository: "other/api", Number: 42, Title: "Two", HeadBranch: "feature/two", BaseBranch: "main", State: domain.StateOpen, UpdatedAt: now},
		{Key: domain.PRKey{Host: "github.com", NodeID: "three"}, Repository: "acme/web", Number: 142, Title: "Three", HeadBranch: "feature/three", BaseBranch: "main", State: domain.StateOpen, UpdatedAt: now},
	}
	state.Apply(domain.TabMine, values, len(values), false, now)
	state.Baseline = true
	return Model{config: config.Default(), store: state, tab: domain.TabMine, previewVisible: true, width: 120, height: 30, markdown: &markdownCache{}}
}

func key(value string) tea.KeyPressMsg {
	switch value {
	case "z":
		return tea.KeyPressMsg(tea.Key{Code: 'z', Text: "z"})
	default:
		return tea.KeyPressMsg(tea.Key{Text: value})
	}
}

func TestActivityRendersCommentMarkdown(t *testing.T) {
	model := testModel()
	prKey := model.filtered(model.tab)[0]
	pr := model.store.Entities[prKey]
	pr.CommentSnapshots = []domain.CommentSnapshot{
		{ID: "c1", Actor: "reviewer", Body: "Looks **good**, see `main.go`", UpdatedAt: time.Now()},
	}
	text := ansi.Strip(strings.Join(model.previewActivity(pr, 60), "\n"))
	if strings.Contains(text, "**") || strings.Contains(text, "`") || !strings.Contains(text, "Looks good, see") || !strings.Contains(text, "main.go") {
		t.Fatalf("comment markdown not rendered:\n%s", text)
	}
}

func TestRenderMarkdownFormatsBody(t *testing.T) {
	lines := renderMarkdown("## Summary\n\n- **bold** item\n- `code` item", 40, false)
	text := ansi.Strip(strings.Join(lines, "\n"))
	for _, raw := range []string{"**", "`", "- "} {
		if strings.Contains(text, raw) {
			t.Fatalf("markdown syntax %q not rendered:\n%s", raw, text)
		}
	}
	for _, want := range []string{"Summary", "• bold item", "code"} {
		if !strings.Contains(text, want) {
			t.Fatalf("rendered markdown missing %q:\n%s", want, text)
		}
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > 40 {
			t.Fatalf("line exceeds width: %q", ansi.Strip(line))
		}
	}
}

func TestPreviewOverflowDoesNotMutateMarkdownCache(t *testing.T) {
	model := testModel()
	key := model.filtered(model.tab)[0]
	body := strings.Repeat("A distinct line of cached Markdown.\n", 50)
	model.store.SetDescriptions(map[domain.PRKey]string{key: body})
	width, height := model.previewSize()
	before := strings.Join(model.markdown.render(body, width, false), "\n")

	for scroll := range 10 {
		model.previewScrollKey = key
		model.previewScroll = scroll
		model.previewView(width, height)
	}

	after := strings.Join(model.markdown.render(body, width, false), "\n")
	if after != before {
		t.Fatal("preview overflow markers mutated cached Markdown")
	}
}

func TestSpinnerRunsOnlyWhileLoading(t *testing.T) {
	model := testModel()
	model.spinner = spinner.New(spinner.WithSpinner(spinner.Dot))
	selected := model.filtered(model.tab)[0]
	model.descriptionRequests = map[domain.PRKey]descriptionState{selected: descriptionPending}
	updated, command := model.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	model = updated.(Model)
	if !model.spinning || command == nil {
		t.Fatal("spinner not started while loading")
	}
	if !strings.Contains(ansi.Strip(model.View().Content), model.spinner.View()) {
		t.Fatal("spinner frame missing next to loading description")
	}
	updated, command = model.Update(model.spinner.Tick())
	model = updated.(Model)
	if command == nil {
		t.Fatal("spinner stopped ticking while loading")
	}
	delete(model.descriptionRequests, selected)
	updated, command = model.Update(model.spinner.Tick())
	model = updated.(Model)
	if model.spinning || command != nil {
		t.Fatal("spinner kept ticking after loading finished")
	}
	if strings.Contains(ansi.Strip(model.View().Content), ansi.Strip(model.spinner.View())+" Loading") {
		t.Fatal("spinner frame shown after loading finished")
	}
}

func TestSelectedDescriptionLoadsOnDemandAndPersists(t *testing.T) {
	model := testModel()
	model.client = &ghapi.Client{}
	selected := model.filtered(model.tab)[0]
	other := model.filtered(model.tab)[1]
	updated, command := model.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	model = updated.(Model)
	if command == nil || model.descriptionRequests[selected] != descriptionPending {
		t.Fatal("selected description not requested on demand")
	}
	if model.requestDescriptions([]domain.PRKey{selected}) != nil {
		t.Fatal("pending description requested twice")
	}
	updated, _ = model.Update(descriptionsLoadedMsg{keys: []domain.PRKey{selected, other}, bodies: map[string]string{selected.NodeID: "**hi**"}})
	model = updated.(Model)
	if model.store.Descriptions[selected] != "**hi**" || model.descriptionRequests[selected] != 0 {
		t.Fatal("loaded description not stored")
	}
	if model.descriptionRequests[other] != descriptionFailed {
		t.Fatal("description missing from response not marked failed")
	}
	if model.requestDescriptions([]domain.PRKey{other}) != nil {
		t.Fatal("failed description retried before next refresh")
	}
	model.beginRefresh()
	if model.descriptionRequests[other] != 0 {
		t.Fatal("failed description not reset on refresh")
	}
}

func TestDescriptionErrorDoesNotRetryOnEveryUpdate(t *testing.T) {
	model := testModel()
	model.client = &ghapi.Client{}
	selected := model.filtered(model.tab)[0]
	model.descriptionRequests = map[domain.PRKey]descriptionState{selected: descriptionPending}
	updated, _ := model.Update(descriptionsLoadedMsg{keys: []domain.PRKey{selected}, err: errors.New("boom")})
	model = updated.(Model)
	if model.descriptionRequests[selected] != descriptionFailed {
		t.Fatal("failed request not marked failed")
	}
	if _, command := model.Update(tea.WindowSizeMsg{Width: 120, Height: 30}); command != nil {
		t.Fatal("failed description retried on unrelated update")
	}
	if !strings.Contains(ansi.Strip(model.View().Content), "Description could not be loaded.") {
		t.Fatal("failure not shown in overview")
	}
}

func repositoryModel(t *testing.T) Model {
	t.Helper()
	updated, _ := testModel().Update(key("z"))
	model := updated.(Model)
	if model.mode != modeRepos {
		t.Fatalf("z did not open repository panel, mode %d", model.mode)
	}
	updated, _ = model.Update(repositoriesLoadedMsg{values: []domain.Repository{
		{FullName: "acme/web", Owner: "acme", URL: "https://github.com/acme/web"},
		{FullName: "me/dots", Owner: "me", URL: "https://github.com/me/dots"},
		{FullName: "acme/api", Owner: "acme", URL: "https://github.com/acme/api"},
	}})
	return updated.(Model)
}

func TestRepositoryPanelGroupsPersonalFirst(t *testing.T) {
	model := repositoryModel(t)
	var names []string
	for _, repository := range model.filteredRepositories() {
		names = append(names, repository.FullName)
	}
	if !slices.Equal(names, []string{"me/dots", "acme/api", "acme/web"}) {
		t.Fatalf("unexpected order %v", names)
	}
	view := ansi.Strip(model.View().Content)
	personal, acme := strings.Index(view, "\nPersonal"), strings.Index(view, "\nacme ")
	if personal < 0 || acme < personal || !strings.Contains(view, "\n▶ dots") {
		t.Fatalf("panel not grouped:\n%s", view)
	}
}

func TestRepositoryPanelSearchAndOpen(t *testing.T) {
	model := repositoryModel(t)
	for _, value := range []string{"/", "w", "e", "b"} {
		updated, _ := model.Update(key(value))
		model = updated.(Model)
	}
	values := model.filteredRepositories()
	if model.mode != modeRepoSearch || len(values) != 1 || values[0].FullName != "acme/web" {
		t.Fatalf("search did not filter repositories: mode %d, %v", model.mode, values)
	}
	updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	model = updated.(Model)
	if model.mode != modeRepos {
		t.Fatal("enter did not leave repository search")
	}
	_, command := model.updateRepos(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if command == nil {
		t.Fatal("enter did not open selected repository")
	}
	updated, _ = model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	if updated.(Model).mode != modeRepos || updated.(Model).repoFilter != "" {
		t.Fatal("esc did not clear the repository filter")
	}
}

func TestRepositoryPanelGGAndGJumpToTopAndBottom(t *testing.T) {
	model := repositoryModel(t)
	updated, _ := model.Update(key("G"))
	model = updated.(Model)
	if model.repoSelected != 2 {
		t.Fatalf("G did not jump to last repository, selected %d", model.repoSelected)
	}
	updated, _ = model.Update(key("g"))
	model = updated.(Model)
	if model.repoSelected != 2 || !model.pendingG {
		t.Fatalf("first g should only arm the sequence, selected %d pending %v", model.repoSelected, model.pendingG)
	}
	updated, _ = model.Update(key("g"))
	model = updated.(Model)
	if model.repoSelected != 0 || model.pendingG {
		t.Fatalf("gg did not jump to first repository, selected %d", model.repoSelected)
	}
}

func TestRepositoryPanelReplacesPullRequestListWithSameGeometry(t *testing.T) {
	model := repositoryModel(t)
	normal := testModel().withVisibleKeys()
	dashboard := ansi.Strip(normal.dashboardView())
	view := ansi.Strip(model.withVisibleKeys().dashboardView())
	if strings.Count(view, "\n") != strings.Count(dashboard, "\n") {
		t.Fatalf("repository view height %d differs from dashboard %d", strings.Count(view, "\n"), strings.Count(dashboard, "\n"))
	}
	if strings.Contains(view, "acme/api #42") || !strings.Contains(view, "Filter repositories…") {
		t.Fatalf("pull request list not replaced:\n%s", view)
	}
	if !strings.Contains(view, "me/dots") || !strings.Contains(view, "Loading README…") {
		t.Fatalf("preview does not show selected repository README:\n%s", view)
	}
	updated, _ := model.Update(readmeLoadedMsg{repository: "me/dots", body: "# Dotfiles\n\nmy configuration"})
	view = ansi.Strip(updated.(Model).withVisibleKeys().dashboardView())
	if !strings.Contains(view, "my configuration") {
		t.Fatalf("README not rendered in preview:\n%s", view)
	}
	updated, _ = updated.(Model).Update(readmeLoadedMsg{repository: "me/dots"})
	if !strings.Contains(ansi.Strip(updated.(Model).withVisibleKeys().dashboardView()), "No README.") {
		t.Fatal("missing README not reported")
	}
}

func TestRepositoryPanelHidesPullRequestTabs(t *testing.T) {
	normal := ansi.Strip(testModel().withVisibleKeys().dashboardView())
	view := ansi.Strip(repositoryModel(t).withVisibleKeys().dashboardView())
	if !strings.Contains(normal, "my PRs") {
		t.Fatalf("tabs missing from pull request view:\n%s", normal)
	}
	for _, title := range []string{"my PRs", "review", "mentions"} {
		if strings.Contains(view, title) {
			t.Fatalf("tab %q visible in repository panel:\n%s", title, view)
		}
	}
}

func TestRepositorySearchEscReturnsToAllRepositories(t *testing.T) {
	escape := tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape})
	for _, confirm := range []bool{false, true} {
		model := repositoryModel(t)
		for _, value := range []string{"/", "w", "e", "b"} {
			updated, _ := model.Update(key(value))
			model = updated.(Model)
		}
		if confirm {
			updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
			model = updated.(Model)
		}
		updated, _ := model.Update(escape)
		model = updated.(Model)
		if model.mode != modeRepos || model.repoFilter != "" || len(model.filteredRepositories()) != 3 {
			t.Fatalf("confirm=%v: esc did not return to all repositories: mode %d, filter %q", confirm, model.mode, model.repoFilter)
		}
		updated, _ = model.Update(escape)
		if updated.(Model).mode != modeNormal {
			t.Fatalf("confirm=%v: esc without filter did not close panel", confirm)
		}
	}
}

func TestRepositoryPanelMouseScrollAndClick(t *testing.T) {
	model := repositoryModel(t)
	updated, _ := model.Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelDown}))
	model = updated.(Model)
	if repository, _ := model.selectedRepository(); repository.FullName != "acme/api" {
		t.Fatalf("wheel down selected %s", repository.FullName)
	}
	updated, _ = model.Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelUp}))
	model = updated.(Model)
	if repository, _ := model.selectedRepository(); repository.FullName != "me/dots" {
		t.Fatalf("wheel up selected %s", repository.FullName)
	}
	lineOf := func(prefix string) int {
		for index, line := range strings.Split(ansi.Strip(model.withVisibleKeys().dashboardView()), "\n") {
			if strings.HasPrefix(line, prefix) {
				return index
			}
		}
		t.Fatalf("line %q not rendered", prefix)
		return -1
	}
	updated, _ = model.Update(tea.MouseClickMsg(tea.Mouse{Button: tea.MouseLeft, X: 3, Y: lineOf("  web")}))
	model = updated.(Model)
	if repository, _ := model.selectedRepository(); repository.FullName != "acme/web" {
		t.Fatalf("click selected %s", repository.FullName)
	}
	updated, _ = model.Update(tea.MouseClickMsg(tea.Mouse{Button: tea.MouseLeft, X: 3, Y: lineOf("acme ")}))
	if repository, _ := updated.(Model).selectedRepository(); repository.FullName != "acme/web" {
		t.Fatalf("clicking a group header changed selection to %s", repository.FullName)
	}
}

func TestRepositorySearchMatchesNameOnlyAndArrowDownEntersList(t *testing.T) {
	model := repositoryModel(t)
	for _, value := range []string{"/", "a", "c", "m", "e"} {
		updated, _ := model.Update(key(value))
		model = updated.(Model)
	}
	if values := model.filteredRepositories(); len(values) != 0 {
		t.Fatalf("organisation name matched repositories %v", values)
	}
	model.repoFilter = "api"
	updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	model = updated.(Model)
	repository, _ := model.selectedRepository()
	if model.mode != modeRepos || model.repoFilter != "api" || repository.FullName != "acme/api" {
		t.Fatalf("arrow down did not enter filtered list: mode %d, filter %q, selected %s", model.mode, model.repoFilter, repository.FullName)
	}
}

func TestRepositorySearchHidesSelectionUntilListIsFocused(t *testing.T) {
	model := repositoryModel(t)
	updated, _ := model.Update(key("/"))
	model = updated.(Model)
	if view := ansi.Strip(model.withVisibleKeys().dashboardView()); strings.Contains(view, "▶") {
		t.Fatalf("selection shown while typing in search bar:\n%s", view)
	}
	updated, _ = model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	if view := ansi.Strip(updated.(Model).withVisibleKeys().dashboardView()); !strings.Contains(view, "\n▶ dots") {
		t.Fatalf("first arrow down did not select first repository:\n%s", view)
	}
}

func TestCachedRepositoriesShowImmediatelyAndRefreshKeepsSelection(t *testing.T) {
	model := testModel()
	model.store.Baseline = false
	cached := store.New(model.store.Account)
	cached.Repositories = []domain.Repository{
		{FullName: "me/dots", Owner: "me"},
		{FullName: "acme/web", Owner: "acme"},
	}
	updated, _ := model.Update(cacheLoadedMsg{state: cached})
	updated, _ = updated.(Model).Update(key("z"))
	model = updated.(Model)
	model.repoSelected = 1
	if !model.reposLoaded || !strings.Contains(ansi.Strip(model.withVisibleKeys().dashboardView()), "▶ web") {
		t.Fatalf("cached repositories not shown immediately:\n%s", ansi.Strip(model.withVisibleKeys().dashboardView()))
	}
	model.cachePath = t.TempDir() + "/state.json"
	updated, command := model.Update(repositoriesLoadedMsg{values: []domain.Repository{
		{FullName: "me/dots", Owner: "me"},
		{FullName: "acme/api", Owner: "acme"},
		{FullName: "acme/web", Owner: "acme"},
	}})
	model = updated.(Model)
	if repository, _ := model.selectedRepository(); repository.FullName != "acme/web" || len(model.store.Repositories) != 3 {
		t.Fatalf("refresh lost selection or list: selected %s, %d repositories", repository.FullName, len(model.store.Repositories))
	}
	runCommand(command)
	saved, err := store.LoadCache(model.cachePath, model.store.Account)
	if err != nil || len(saved.Repositories) != 3 {
		t.Fatalf("refreshed repositories not persisted: %v, %v", err, saved.Repositories)
	}
}

func TestLateCacheDoesNotOverwriteFreshRepositories(t *testing.T) {
	model := testModel()
	model.store.Baseline = false
	updated, _ := model.Update(repositoriesLoadedMsg{values: []domain.Repository{{FullName: "me/fresh", Owner: "me"}}})
	stale := store.New(model.store.Account)
	stale.Repositories = []domain.Repository{{FullName: "me/stale", Owner: "me"}}
	updated, _ = updated.(Model).Update(cacheLoadedMsg{state: stale})
	if repositories := updated.(Model).store.Repositories; len(repositories) != 1 || repositories[0].FullName != "me/fresh" {
		t.Fatalf("stale cache overwrote fresh repositories: %v", repositories)
	}
}

func runCommand(command tea.Cmd) {
	if command == nil {
		return
	}
	if batch, ok := command().(tea.BatchMsg); ok {
		for _, inner := range batch {
			runCommand(inner)
		}
	}
}

func TestSearchRequiresContiguousTermsInAnyOrder(t *testing.T) {
	model := testModel()
	model.store.Repositories = []domain.Repository{
		{FullName: "acme/admin-dashboard", Owner: "acme"},
		{FullName: "acme/keycloak-poc-advisor-fe-dummy", Owner: "acme"},
		{FullName: "acme/asdf-tools", Owner: "acme"},
	}
	cases := map[string][]string{
		"asd":        {"acme/asdf-tools"},
		"ASD":        {"acme/asdf-tools"},
		"a s d":      {"acme/admin-dashboard", "acme/keycloak-poc-advisor-fe-dummy", "acme/asdf-tools"},
		"dash admin": {"acme/admin-dashboard"},
		"acme":       nil,
	}
	for query, want := range cases {
		model.repoFilter = query
		var got []string
		for _, repository := range model.filteredRepositories() {
			got = append(got, repository.FullName)
		}
		if !slices.Equal(got, want) {
			t.Errorf("query %q: got %v, want %v", query, got, want)
		}
	}
	model.filters[domain.TabMine] = "ne"
	if keys := model.filtered(domain.TabMine); len(keys) != 1 || model.store.Entities[keys[0]].Title != "One" {
		t.Fatalf("pull request search is not contiguous: %d matches", len(keys))
	}
	model.filters[domain.TabMine] = "main one"
	if keys := model.filtered(domain.TabMine); len(keys) != 1 || model.store.Entities[keys[0]].Title != "One" {
		t.Fatalf("pull request search did not require every term: %d matches", len(keys))
	}
}

func TestNotificationPanelShowsInboxAndTogglesWithN(t *testing.T) {
	model := testModel().withVisibleKeys()
	var pr domain.PullRequest
	for _, value := range model.store.Entities {
		pr = value
		break
	}
	updated, _ := model.Update(key("n"))
	model = updated.(Model)
	if model.mode != modeNotifications {
		t.Fatal("n did not open the notification panel")
	}
	if !strings.Contains(ansi.Strip(model.dashboardView()), "Loading notifications…") || (model.client != nil && !model.animating()) {
		t.Fatal("loading state not shown")
	}
	if strings.Contains(ansi.Strip(model.dashboardView()), "esc close") {
		t.Fatal("footer legend still shown")
	}
	values := []domain.Notification{
		{ID: "1", Reason: "author", Unread: true, UpdatedAt: time.Now(), Repository: pr.Repository, Number: pr.Number, Title: pr.Title, URL: pr.URL, State: domain.StateMerged, PR: pr},
		{ID: "2", Reason: "review_requested", UpdatedAt: time.Now(), Repository: "acme/web", Number: 8, Title: "Add page", URL: "https://github.com/acme/web/pull/8", State: domain.StateOpen},
	}
	updated, _ = model.Update(notificationsLoadedMsg{values: values})
	model = updated.(Model)
	view := ansi.Strip(model.withVisibleKeys().dashboardView())
	if !strings.Contains(view, "Notifications 2/20") || !strings.Contains(view, fmt.Sprintf("%s #%d", pr.Repository, pr.Number)) || !strings.Contains(view, pr.Title) || !strings.Contains(view, "acme/web #8") || !strings.Contains(view, "review requested") || !strings.Contains(view, "merged") {
		t.Fatalf("notifications not rendered like pull request rows:\n%s", view)
	}
	if !strings.Contains(view, pr.Title) {
		t.Fatalf("preview does not show the selected notification's pull request:\n%s", view)
	}
	_, command := model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if command == nil {
		t.Fatal("enter did not open the pull request")
	}
	updated, _ = model.Update(key("j"))
	if updated.(Model).notificationIndex != 1 || !strings.Contains(ansi.Strip(updated.(Model).withVisibleKeys().dashboardView()), "no longer available") {
		t.Fatal("moving selection did not switch the preview")
	}
	updated, _ = model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	if updated.(Model).focus != 1 {
		t.Fatal("tab did not focus the preview")
	}
	updated, _ = updated.(Model).Update(key("j"))
	if updated.(Model).notificationIndex != 0 {
		t.Fatal("j moved the notification selection while the preview was focused")
	}
	updated, command = model.Update(key("q"))
	if command != nil || updated.(Model).mode != modeNotifications {
		t.Fatal("q must do nothing in the notification panel")
	}
	updated, _ = model.Update(key("n"))
	if updated.(Model).mode != modeNormal {
		t.Fatal("n did not close the panel")
	}
}

func TestNotificationFilterNarrowsListAndEscClears(t *testing.T) {
	model := testModel().withVisibleKeys()
	model.mode = modeNotifications
	model.notificationsLoaded = true
	model.notifications = []domain.Notification{
		{ID: "1", Repository: "acme/api", Number: 42, Title: "Fix login", URL: "https://github.com/acme/api/pull/42", State: domain.StateOpen},
		{ID: "2", Repository: "acme/web", Number: 8, Title: "Add page", URL: "https://github.com/acme/web/pull/8", State: domain.StateOpen},
	}
	updated, _ := model.Update(key("/"))
	model = updated.(Model)
	if model.mode != modeNotificationSearch {
		t.Fatal("/ did not open notification search")
	}
	for _, character := range "web" {
		updated, _ = model.Update(key(string(character)))
		model = updated.(Model)
	}
	if values := model.filteredNotifications(); len(values) != 1 || values[0].ID != "2" {
		t.Fatalf("filter did not narrow notifications: %d", len(values))
	}
	updated, _ = model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	model = updated.(Model)
	if model.mode != modeNotifications || model.notificationFilter != "web" {
		t.Fatal("enter did not keep the filter and return to the list")
	}
	updated, _ = model.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	model = updated.(Model)
	if model.mode != modeNotifications || model.notificationFilter != "" || len(model.filteredNotifications()) != 2 {
		t.Fatal("esc did not clear the filter first")
	}
}

func TestNotificationPanelMouseScrollAndClick(t *testing.T) {
	model := testModel()
	pr := model.store.Entities[model.store.Tabs[domain.TabMine][0]]
	model.mode, model.notificationsLoaded = modeNotifications, true
	model.notifications = []domain.Notification{
		{ID: "1", Repository: pr.Repository, Number: pr.Number, Title: pr.Title, URL: pr.URL, State: domain.StateOpen, PR: pr},
		{ID: "2", Repository: "acme/web", Number: 8, Title: "Add page", URL: "https://github.com/acme/web/pull/8", State: domain.StateOpen},
	}
	updated, _ := model.Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelDown}))
	if got := updated.(Model).notificationIndex; got != 1 {
		t.Fatalf("wheel down selected %d, want 1", got)
	}
	updated, _ = updated.(Model).Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelUp}))
	if got := updated.(Model).notificationIndex; got != 0 {
		t.Fatalf("wheel up selected %d, want 0", got)
	}
	lines := strings.Split(ansi.Strip(model.View().Content), "\n")
	target := -1
	for y, line := range lines {
		if strings.Contains(line, "Add page") {
			target = y
			break
		}
	}
	updated, _ = model.Update(tea.MouseClickMsg(tea.Mouse{X: 5, Y: target, Button: tea.MouseLeft}))
	if got := updated.(Model).notificationIndex; got != 1 {
		t.Fatalf("clicked notification %d, want 1", got)
	}
	leftWidth, _, _, _ := model.paneSizes()
	for y, line := range lines {
		runes := []rune(line)
		if len(runes) <= leftWidth {
			continue
		}
		right := string(runes[leftWidth:])
		if offset := strings.Index(right, "Checks ("); offset >= 0 {
			x := leftWidth + len([]rune(right[:offset]))
			updated, _ = model.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
			if got := updated.(Model); got.focus != 1 || got.previewSection != 1 {
				t.Fatalf("clicking Checks label: focus %d section %d", got.focus, got.previewSection)
			}
			return
		}
	}
	t.Fatal("Checks label not found in notification preview")
}

func TestQOnlyQuitsFromPullRequestScreen(t *testing.T) {
	_, command := testModel().Update(key("q"))
	if command == nil {
		t.Fatal("q did not quit from the pull request screen")
	}
	model := repositoryModel(t)
	updated, _ := model.Update(key("q"))
	if updated.(Model).mode != modeRepos {
		t.Fatal("q closed the repository panel")
	}
}

func TestExcludePatternFiltersRepositories(t *testing.T) {
	model := testModel()
	model.mode, model.settings = modeSettings, ui.NewSettings(model.config, 0, 0)
	model.settings.Cursor = 6
	updated, _ := model.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	got := updated.(Model)
	if !got.settings.Editing {
		t.Fatal("tab on exclude must open the input")
	}
	for _, text := range []string{"[", "x"} {
		updated, _ = got.updateSettings(key(text))
		got = updated.(Model)
	}
	updated, _ = got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	got = updated.(Model)
	if !got.settings.Editing || got.settings.InputErr == "" {
		t.Fatal("invalid regex must keep the input open with an error")
	}
	got.settings.Input = "^other/, web$"
	updated, _ = got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	got = updated.(Model)
	if got.settings.Editing || got.settings.Exclude != "^other/, web$" {
		t.Fatalf("pattern not applied: %#v", got.settings)
	}
	value := got.settings.Config(got.config)
	got.excludes, _ = config.CompileExclude(value.ExcludePattern)
	keys := got.filtered(domain.TabMine)
	if len(keys) != 1 || got.store.Entities[keys[0]].Repository != "acme/api" {
		t.Fatalf("excluded repositories still visible: %v", keys)
	}
	got.notifications = []domain.Notification{{Repository: "other/api", Title: "x"}, {Repository: "acme/api", Title: "y"}}
	if values := got.filteredNotifications(); len(values) != 1 || values[0].Repository != "acme/api" {
		t.Fatalf("notifications not filtered: %v", values)
	}
	got.settings.Cursor = 6
	updated, _ = got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	got = updated.(Model)
	if got.settings.Exclude != "" || got.settings.Editing {
		t.Fatalf("tab on a set pattern must switch to None: %#v", got.settings)
	}
	updated, _ = got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	got = updated.(Model)
	if !got.settings.Editing || got.settings.Input != "^other/, web$" {
		t.Fatalf("tab on None must reopen the prompt with the last pattern: %#v", got.settings)
	}
	updated, _ = got.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	if updated.(Model).settings.Exclude != "" {
		t.Fatal("esc must leave it as None")
	}
}
