// Package app renders adaptive dashboard, preview, settings, and account views.
// FEATURE: Terminal Dashboard
package app

import (
	"fmt"
	"image/color"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
	ghapi "github.com/gennaro-tedesco/gh-radar/internal/github"
)

func (m Model) View() tea.View {
	m = m.withVisibleKeys()
	var content string
	switch m.mode {
	case modeSettings:
		content = m.settingsView()
	case modeConfirmAll:
		content = m.dashboardView() + "\n" +
			lipgloss.NewStyle().Bold(true).Foreground(themeColor(m.palette().Accent)).Render("Acknowledge all local activity? y/N")
	default:
		content = m.dashboardView()
	}
	view := tea.NewView(content)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

func (m Model) paneSizes() (leftWidth, previewWidth, gutterWidth, bodyHeight int) {
	bodyHeight = max(6, m.height-lipgloss.Height(m.tabsView())-lipgloss.Height(m.footerView())-2)
	if m.previewVisible {
		previewWidth = max(36, m.width*38/100)
		gutterWidth = 4
	}
	leftWidth = max(35, m.width-previewWidth-gutterWidth)
	return leftWidth, previewWidth, gutterWidth, bodyHeight
}

func (m Model) dashboardView() string {
	nav := m.tabsView()
	footer := m.footerView()
	leftWidth, previewWidth, gutterWidth, bodyHeight := m.paneSizes()
	repositories := m.mode == modeRepos || m.mode == modeRepoSearch
	notifications := m.mode == modeNotifications || m.mode == modeNotificationSearch
	left := m.leftPaneView(leftWidth, bodyHeight)
	if repositories {
		left = m.repositoriesView(leftWidth, bodyHeight)
	}
	if notifications {
		left = m.notificationsView(leftWidth, bodyHeight)
	}
	body := left
	if m.previewVisible {
		gutter := strings.Repeat(" ", gutterWidth)
		preview := m.previewView
		if repositories {
			preview = m.readmeView
		}
		if notifications {
			preview = m.notificationDetailView
		}
		right := fitBlock(preview(m.previewSize()), previewWidth, bodyHeight)
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, gutter, right)
	}
	return nav + body + "\n" + m.focusLineView(leftWidth, previewWidth, gutterWidth) + "\n" + footer
}

func (m Model) focusLineView(leftWidth, previewWidth, gutterWidth int) string {
	segment := func(width int, focused bool) string {
		if !focused {
			return strings.Repeat(" ", width)
		}
		return lipgloss.NewStyle().Foreground(themeColor(m.palette().Accent)).Render(strings.Repeat("─", width))
	}
	line := segment(leftWidth, m.focus == 0)
	if m.previewVisible {
		line += strings.Repeat(" ", gutterWidth) + segment(previewWidth, m.focus == 1)
	}
	return line
}

func (m Model) tabsView() string {
	if m.mode == modeRepos || m.mode == modeRepoSearch || m.mode == modeNotifications || m.mode == modeNotificationSearch {
		return "\n\n"
	}
	titles := make([]string, 0, domain.TabCount)
	for tab := domain.Tab(0); tab < domain.TabCount; tab++ {
		titles = append(titles, m.tabTitle(tab))
	}
	return m.tabBar(titles, int(m.tab), func(index int) bool { return m.tabHasEntries(domain.Tab(index)) })
}

func (m Model) tabBar(titles []string, active int, enabled func(int) bool) string {
	muted := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
	accent := lipgloss.NewStyle().Foreground(themeColor(m.palette().Accent))
	parts := make([]string, 0, len(titles))
	underline := ""
	for index, title := range titles {
		style := lipgloss.NewStyle().
			Padding(0, 1).
			Foreground(lipgloss.Color("#A7B7BC"))
		rule, char := muted, "─"
		if index == active {
			style = style.
				Bold(true).
				Foreground(lipgloss.Color("#BFD7FF"))
			rule, char = accent, "━"
		} else if !enabled(index) {
			style = style.Foreground(themeColor(m.palette().Muted))
		}
		label := style.Render(title)
		parts = append(parts, label)
		underline += rule.Render(strings.Repeat(char, lipgloss.Width(label))) + muted.Render("─")
	}
	tabs := strings.Join(parts, " ")
	underline += muted.Render(strings.Repeat("─", max(0, m.width-lipgloss.Width(tabs)-1)))
	bar := ansi.Truncate(tabs, max(1, m.width), "")
	rule := ansi.Truncate(underline, max(1, m.width), "")
	return bar + "\n" + rule + "\n"
}

func (m Model) tabTitle(tab domain.Tab) string {
	return fmt.Sprintf("%s (%d)", tabLabel(tab), len(m.filtered(tab)))
}

func (m Model) filterView(width int) string {
	scope := m.scopes[m.tab].name()
	total := max(m.store.Total[m.tab], len(m.scopedKeys(m.tab)))
	if m.scopes[m.tab] == scopeDismissed {
		total = len(m.store.DismissedIn[m.tab])
	}
	tag := fmt.Sprintf(" %s %d/%d ", scope, len(m.filtered(m.tab)), total)
	if m.scopeLoading[m.tab] {
		tag = fmt.Sprintf(" %s %s ", scope, strings.TrimSpace(ansi.Strip(m.spinner.View())))
	}
	return m.searchBox(width, m.filters[m.tab], "Filter pull requests…", m.mode == modeSearch, tag, "⌕ ")
}

func (m Model) searchBox(width int, value, placeholder string, active bool, label, icon string) string {
	if value == "" && !active {
		value = placeholder
	}
	if active {
		value += "█"
	}
	border := themeColor(m.palette().Muted)
	if active {
		border = themeColor(m.palette().Accent)
	}
	inner := max(1, width-4)
	tag := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#BFD7FF")).
		Background(lipgloss.Color("#30364A")).
		Bold(true).
		Render(label)
	text := icon + ansi.Truncate(value, max(1, inner-lipgloss.Width(tag)-3), "…")
	top := lipgloss.NewStyle().Foreground(border).Render("╭" + strings.Repeat("─", inner+2) + "╮")
	middleText := text + strings.Repeat(" ", max(1, inner-lipgloss.Width(text)-lipgloss.Width(tag))) + tag
	middle := lipgloss.NewStyle().Foreground(border).Render("│") + " " + fitLine(middleText, inner) + " " +
		lipgloss.NewStyle().Foreground(border).Render("│")
	bottom := lipgloss.NewStyle().Foreground(border).Render("╰" + strings.Repeat("─", inner+2) + "╯")
	return top + "\n" + middle + "\n" + bottom
}

func (m Model) repositoriesView(width, height int) string {
	values := m.filteredRepositories()
	tag := fmt.Sprintf(" Repositories %d/%d ", len(values), len(m.store.Repositories))
	search := m.searchBox(width, m.repoFilter, "Filter repositories…", m.mode == modeRepoSearch, tag, "⌕ ")
	listHeight := max(1, height-lipgloss.Height(search)-1)
	return fitBlock(search+"\n\n"+m.repositoryList(values, width, listHeight), width, height)
}

func (m Model) notificationsView(width, height int) string {
	values := m.filteredNotifications()
	tag := fmt.Sprintf(" Notifications %d/%d ", len(values), ghapi.NotificationLimit)
	if m.notificationsLoading {
		tag = fmt.Sprintf(" Notifications %s ", strings.TrimSpace(ansi.Strip(m.spinner.View())))
	}
	header := m.searchBox(width, m.notificationFilter, "Filter notifications…", m.mode == modeNotificationSearch, tag, "⌕ ")
	switch {
	case !m.notificationsLoaded && m.notificationsErr != nil:
		return fitBlock(header+"\n\nNotifications could not be loaded.", width, height)
	case !m.notificationsLoaded:
		return fitBlock(header+"\n\nLoading notifications…", width, height)
	case len(m.notifications) == 0:
		return fitBlock(header+"\n\nNo notifications yet.", width, height)
	case len(values) == 0:
		return fitBlock(header+"\n\nNo matching notifications.", width, height)
	}
	selected := min(m.notificationIndex, len(values)-1)
	listHeight := max(1, height-lipgloss.Height(header)-1)
	lines := make([]string, 0, listHeight)
	for _, index := range listWindow(make([]listRow, len(values)), selected, listHeight) {
		value := values[index]
		unread := " "
		if value.Unread {
			unread = m.unreadDot(notificationKind(value), value.State)
		}
		lines = append(lines, m.prRowLines(notificationPR(value), width, index == selected, false, false, unread, nil, "", lipgloss.NewStyle().Foreground(m.activityColor(notificationKind(value), value.State)).Render(notificationLabel(value)))...)
	}
	return fitBlock(header+"\n\n"+strings.Join(lines, "\n"), width, height)
}

func notificationPR(value domain.Notification) domain.PullRequest {
	pr := value.PR
	if pr.Number == 0 {
		pr = domain.PullRequest{Key: value.PR.Key, Repository: value.Repository, Number: value.Number, Title: value.Title, URL: value.URL, State: value.State}
	}
	pr.UpdatedAt = value.UpdatedAt
	return pr
}

func notificationKind(value domain.Notification) domain.ActivityKind {
	if value.State != domain.StateOpen {
		return domain.ActivityLifecycle
	}
	switch value.Reason {
	case "review_requested":
		return domain.ActivityRequest
	case "ci_activity":
		return domain.ActivityCheck
	}
	return domain.ActivityComment
}

func notificationLabel(value domain.Notification) string {
	switch value.State {
	case domain.StateMerged:
		return "merged"
	case domain.StateClosed:
		return "closed"
	}
	switch value.Reason {
	case "review_requested":
		return "review requested"
	case "mention", "team_mention":
		return "mentioned"
	case "comment":
		return "new comment"
	case "ci_activity":
		return "CI activity"
	case "author":
		return "activity on your PR"
	}
	return strings.ReplaceAll(value.Reason, "_", " ")
}

func (m Model) notificationDetailView(width, height int) string {
	values := m.filteredNotifications()
	if len(values) == 0 {
		return " No notifications."
	}
	value := values[min(m.notificationIndex, len(values)-1)]
	if value.PR.Number == 0 {
		return " Pull request no longer available."
	}
	return m.pullRequestPreview(value.PR, width, height)
}

func (m Model) readmeView(width, height int) string {
	repository, ok := m.selectedRepository()
	if !ok {
		return " Select a repository."
	}
	title := lipgloss.NewStyle().Bold(true).Foreground(themeColor(m.palette().Accent)).Render(repository.FullName)
	rule := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(strings.Repeat("─", width))
	lines := []string{title, rule}
	if body := m.readmes[repository.FullName]; body == "" {
		lines = append(lines, "Loading README…")
	} else {
		lines = append(lines, m.markdown.render(body, max(10, width), m.config.Theme == "catppuccin-latte")...)
	}
	if hidden := len(lines) - height; hidden > 0 {
		lines = lines[:height]
		lines[height-1] = lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(fmt.Sprintf("↓ %d more lines", hidden+1))
	}
	for index, line := range lines {
		lines[index] = " " + line
	}
	return strings.Join(lines, "\n")
}

func (m Model) repositoryList(values []domain.Repository, width, height int) string {
	switch {
	case !m.reposLoaded && m.reposErr != nil:
		return "Repositories could not be loaded."
	case !m.reposLoaded:
		return "Loading repositories…"
	case len(values) == 0:
		return "No repositories matched."
	}
	selected := min(max(0, m.repoSelected), len(values)-1)
	header := lipgloss.NewStyle().Bold(true).Foreground(themeColor(m.palette().Accent))
	rows := repositoryRows(values)
	start := repositoryWindow(rows, selected, height)
	if m.mode == modeRepoSearch {
		selected = -1
	}
	lines := make([]string, 0, height)
	for _, row := range rows[start:min(len(rows), start+height)] {
		repository := values[row.index]
		if row.header {
			label := repository.Owner
			if label == m.store.Account.Login {
				label = "Personal"
			}
			lines = append(lines, header.Render(fitLine(label, width)))
			continue
		}
		marker := "  "
		if row.index == selected {
			marker = "▶ "
		}
		line := fitLine(marker+strings.TrimPrefix(repository.FullName, repository.Owner+"/"), width)
		if row.index == selected {
			line = m.highlightLine(line)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

type repositoryRow struct {
	index  int
	header bool
}

func repositoryRows(values []domain.Repository) []repositoryRow {
	rows := make([]repositoryRow, 0, len(values))
	for index, repository := range values {
		if index == 0 || repository.Owner != values[index-1].Owner {
			rows = append(rows, repositoryRow{index: index, header: true})
		}
		rows = append(rows, repositoryRow{index: index})
	}
	return rows
}

func repositoryWindow(rows []repositoryRow, selected, height int) int {
	line := slices.Index(rows, repositoryRow{index: selected})
	return max(0, min(line-height/2, len(rows)-height))
}

func (m Model) leftPaneView(width, height int) string {
	filter := m.filterView(width)
	commentsStart, checksStart, updatedStart := listColumns(width)
	comments, checks, updated := m.columnHeaders()
	header := centerCell(lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render("Title"), commentsStart)
	header += centerCell(lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(comments), checksStart-commentsStart)
	header += centerCell(lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(checks), updatedStart-checksStart)
	header += centerCell(lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(updated), width-updatedStart)
	header = fitLine(header, width)
	used := lipgloss.Height(filter) + 2
	list := m.listView(max(1, height-used), width)
	return fitBlock(filter+"\n"+header+"\n\n"+list, width, height)
}

func (m Model) listView(height, width int) string {
	keys := m.filtered(m.tab)
	if len(keys) == 0 {
		if m.refreshing && !m.store.Baseline {
			return "Loading pull requests from GitHub…\n\nInitial discovery checks all three global views and may take a few seconds."
		}
		if m.lastError != nil {
			return "Pull requests could not be loaded."
		}
		return "No pull requests loaded or matched."
	}
	rows := m.listRows(m.tab)
	selected := m.selectedListRow(rows)
	visibleRows := listWindow(rows, selected, height)
	lines := make([]string, 0, height)
	for _, row := range visibleRows {
		if rows[row].header {
			lines = append(lines, lipgloss.NewStyle().Bold(true).Foreground(themeColor(m.palette().Accent)).Render(fitLine(rows[row].repository, width)))
			continue
		}
		pr := m.store.Entities[rows[row].key]
		latest, kinds := m.unreadActivity(pr.Key)
		unread := " "
		if latest != "" {
			unread = m.unreadDot(latest, pr.State)
		}
		suffix := ""
		if m.tab != domain.TabMine {
			suffix = " · @" + pr.Author
		}
		lines = append(lines, m.prRowLines(pr, width, row == selected, rows[row].grouped, rows[row].last, unread, kinds, suffix, "")...)
	}
	return strings.Join(lines, "\n")
}

func (m Model) prRowLines(pr domain.PullRequest, width int, selected, grouped, last bool, unread string, kinds map[domain.ActivityKind]bool, suffix, label string) []string {
	marker := " "
	if selected {
		marker = "▶"
	}
	comments := commentCell(pr.ConversationComments)
	if kinds[domain.ActivityComment] {
		comments = lipgloss.NewStyle().Foreground(m.activityColor(domain.ActivityComment, pr.State)).Bold(true).Render(comments)
	}
	checkValue := checkCount(pr.Checks)
	if kinds[domain.ActivityCheck] {
		checkValue = lipgloss.NewStyle().Foreground(m.activityColor(domain.ActivityCheck, pr.State)).Bold(true).Render(checkValue)
	}
	icon := m.stateIcon(pr)
	commentsStart, checksStart, updatedStart := listColumns(width)
	if label != "" {
		commentsStart = max(10, width-notificationLabelWidth-1)
	}
	treeStyle := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
	top, branch, continuation := "", "", ""
	if grouped {
		top, branch, continuation = "│  ", "├─ ", "│  "
		if last {
			branch, continuation = "└─ ", "   "
		}
	}
	prefix := fmt.Sprintf("%s%s%s %s ", marker, treeStyle.Render(branch), unread, icon)
	number := lipgloss.NewStyle().Foreground(lipgloss.Color("#C084FC")).Bold(true).Render(fmt.Sprintf("#%d", pr.Number))
	description := number
	if !grouped {
		description = lipgloss.NewStyle().Foreground(lipgloss.Color("#BFD7FF")).Render(pr.Repository) + " " + number
	}
	description += suffix
	indent := lipgloss.Width(prefix)
	textWidth := max(4, commentsStart-indent)
	padding := " " + treeStyle.Render(continuation) + strings.Repeat(" ", indent-1-lipgloss.Width(continuation))
	topPadding := " " + treeStyle.Render(top) + strings.Repeat(" ", indent-1-lipgloss.Width(top))
	first := fitLine(topPadding+ansi.Truncate(description, textWidth, "…"), width)
	title := lipgloss.NewStyle().Foreground(lipgloss.Color("#D1D5DB")).Render(pr.Title)
	second := fitLine(prefix+ansi.Truncate(title, textWidth, "…"), commentsStart)
	if label != "" {
		second += " " + strings.Repeat(" ", max(0, notificationLabelWidth-ansi.StringWidth(label))) + label
	} else {
		second += centerCell(comments, checksStart-commentsStart)
		second += centerCell(m.coloredCheck(pr.Checks)+" "+checkValue, updatedStart-checksStart)
		second += centerCell(shortAge(time.Since(pr.UpdatedAt)), width-updatedStart)
	}
	second = fitLine(second, width)
	branches := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(pr.BaseBranch + " ← " + pr.HeadBranch)
	third := fitLine(padding+ansi.Truncate(branches, textWidth, "…"), width)
	if selected {
		first = m.highlightLine(lipgloss.NewStyle().Bold(true).Render(first))
		second = m.highlightLine(second)
		third = m.highlightLine(third)
	}
	return []string{first, second, third, fitLine(padding, width)}
}

const (
	prRowHeight            = 4
	notificationLabelWidth = 20
)

func listRowHeight(row listRow) int {
	if row.header {
		return 1
	}
	return prRowHeight
}

func listWindow(rows []listRow, selected, height int) []int {
	start := min(max(0, selected), len(rows)-1)
	used := listRowHeight(rows[start])
	for start > 0 && used+listRowHeight(rows[start-1]) <= height {
		start--
		used += listRowHeight(rows[start])
	}
	end := start
	used = 0
	for end < len(rows) && (end == start || used+listRowHeight(rows[end]) <= height) {
		used += listRowHeight(rows[end])
		end++
	}
	visible := make([]int, 0, end-start+1)
	for index := start; index < end; index++ {
		visible = append(visible, index)
	}
	return visible
}

func (m Model) highlightLine(line string) string {
	background := ansi.Style{}.BackgroundColor(themeColor(m.palette().Highlight)).String()
	return background + strings.ReplaceAll(line, ansi.ResetStyle, ansi.ResetStyle+background) + ansi.ResetStyle
}

func listColumns(width int) (commentsStart, checksStart, updatedStart int) {
	updatedStart = max(26, width-7)
	checksStart = updatedStart - 7
	commentsStart = checksStart - 7
	return commentsStart, checksStart, updatedStart
}

func (m Model) columnHeaders() (comments, checks, updated string) {
	if m.config.IconMode == "ascii" {
		return "Cm", "CI", "Upd"
	}
	return "", "", ""
}

func (m Model) previewView(width, height int) string {
	pr, ok := m.selectedPR()
	if !ok {
		return "Select a pull request."
	}
	return m.pullRequestPreview(pr, width, height)
}

func (m Model) pullRequestPreview(pr domain.PullRequest, width, height int) string {
	head, body, available := m.previewLayout(pr, width, height)
	scroll := min(m.currentPreviewScroll(pr.Key), max(0, len(body)-available))
	visible := slices.Clone(body[scroll:min(len(body), scroll+available)])
	if hidden := len(body) - scroll - available; hidden > 0 && len(visible) > 0 {
		visible[len(visible)-1] = lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(fmt.Sprintf("↓ %d more lines", hidden+1))
	}
	lines := append(strings.Split(head, "\n"), visible...)
	for index, line := range lines {
		lines[index] = " " + line
	}
	return strings.Join(lines, "\n")
}

func (m Model) previewSize() (width, height int) {
	_, previewWidth, _, bodyHeight := m.paneSizes()
	return max(10, previewWidth-2), max(1, bodyHeight)
}

var previewSections = []string{"Overview", "Checks", "Activity"}

func (m Model) previewLayout(pr domain.PullRequest, width, height int) (string, []string, int) {
	header := m.previewHeader(pr, width)
	rule := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(strings.Repeat("─", width))
	head := header + "\n\n" + m.previewNav(pr) + "\n" + rule
	var body []string
	switch m.previewSection {
	case 1:
		body = m.previewChecks(pr, width)
	case 2:
		body = m.previewActivity(pr, width)
	default:
		body = m.previewOverview(pr, width)
	}
	return head, body, max(1, height-lipgloss.Height(head))
}

func (m Model) currentPreviewScroll(key domain.PRKey) int {
	if m.previewScrollKey != key {
		return 0
	}
	return m.previewScroll
}

func (m Model) previewHeader(pr domain.PullRequest, width int) string {
	muted := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
	repository := lipgloss.NewStyle().Foreground(lipgloss.Color("#BFD7FF")).Render(pr.Repository)
	number := lipgloss.NewStyle().Foreground(lipgloss.Color("#C084FC")).Bold(true).Render(fmt.Sprintf("#%d", pr.Number))
	lines := []string{ansi.Truncate(repository+" "+number, width, "…")}
	title := lipgloss.NewStyle().Foreground(themeColor(m.palette().Text)).Bold(true)
	for _, line := range strings.Split(ansi.Wrap(pr.Title, max(10, width), " "), "\n") {
		lines = append(lines, title.Render(line))
	}
	badge := lipgloss.NewStyle().Foreground(lipgloss.Color("#111111")).Background(m.stateColor(pr)).
		Bold(true).Padding(0, 1).Render(pr.StatusLabel())
	author := lipgloss.NewStyle().Foreground(themeColor(m.palette().AccentDim)).Render("@" + pr.Author)
	branch := lipgloss.NewStyle().Foreground(themeColor(m.palette().Accent)).Render(pr.BaseBranch) + muted.Render(" ← ") +
		lipgloss.NewStyle().Foreground(themeColor(m.palette().AccentDim)).Render(pr.HeadBranch)
	rows := [][2]string{
		{"Status", badge},
		{"Author", author},
		{"Branch", branch},
		{"Changes", m.changesSummary(pr)},
		{"Updated", shortAge(time.Since(pr.UpdatedAt)) + " ago"},
		{"CI", m.checksSummary(pr.Checks)},
	}
	lines = append(lines, "")
	for _, row := range rows {
		lines = append(lines, ansi.Truncate(muted.Render(fitLine(row[0], 9))+row[1], width, "…"))
	}
	return strings.Join(lines, "\n")
}

func (m Model) changesSummary(pr domain.PullRequest) string {
	files := "files"
	if pr.ChangedFiles == 1 {
		files = "file"
	}
	return lipgloss.NewStyle().Foreground(themeColor(m.palette().Success)).Render(fmt.Sprintf("+%d", pr.Additions)) + " " +
		lipgloss.NewStyle().Foreground(themeColor(m.palette().Error)).Render(fmt.Sprintf("-%d", pr.Deletions)) +
		lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(fmt.Sprintf(" · %d %s", pr.ChangedFiles, files))
}

func (m Model) checksSummary(value domain.CheckSummary) string {
	if !value.Available {
		return lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render("not available")
	}
	parts := make([]string, 0, 4)
	for _, part := range []struct {
		count int
		label string
		tone  string
	}{
		{value.Failed, "✗ %d failed", m.palette().Error},
		{value.Pending, "… %d pending", m.palette().Warning},
		{value.Passed, "✓ %d passed", m.palette().Success},
		{value.Other, "· %d other", m.palette().Muted},
	} {
		if part.count > 0 {
			parts = append(parts, lipgloss.NewStyle().Foreground(themeColor(part.tone)).Render(fmt.Sprintf(part.label, part.count)))
		}
	}
	if len(parts) == 0 {
		return lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render("no checks")
	}
	return strings.Join(parts, "  ")
}

func (m Model) previewNav(pr domain.PullRequest) string {
	labels := m.previewLabels(pr)
	parts := make([]string, len(labels))
	for index, label := range labels {
		style := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
		if index == m.previewSection {
			style = lipgloss.NewStyle().Foreground(themeColor(m.palette().Accent)).Bold(true).Underline(true)
		}
		parts[index] = style.Render(label)
	}
	return strings.Join(parts, "   ")
}

func (m Model) previewLabels(pr domain.PullRequest) []string {
	return []string{
		previewSections[0],
		fmt.Sprintf("%s (%d)", previewSections[1], len(pr.CheckSnapshots)),
		fmt.Sprintf("%s (%d)", previewSections[2], len(m.activityEntries(pr))),
	}
}

func (m Model) previewOverview(pr domain.PullRequest, width int) []string {
	muted := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
	body, loaded := m.store.Descriptions[pr.Key]
	switch {
	case loaded && body == "":
		return []string{muted.Render("No description provided.")}
	case loaded:
		return m.markdown.render(body, max(10, width), m.config.Theme == "catppuccin-latte")
	case pr.State != domain.StateOpen:
		return []string{muted.Render("Descriptions are only loaded for open pull requests.")}
	case m.descriptionRequests[pr.Key] == descriptionPending:
		return []string{m.spinner.View() + " " + muted.Render("Loading description…")}
	case m.descriptionRequests[pr.Key] == descriptionFailed:
		return []string{muted.Render("Description could not be loaded.")}
	}
	return []string{muted.Render("Loading description…")}
}

func (m Model) previewChecks(pr domain.PullRequest, width int) []string {
	if len(pr.CheckSnapshots) == 0 {
		return []string{lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render("No checks.")}
	}
	rank := func(check domain.CheckSnapshot) int {
		switch {
		case domain.CheckFailed(check.Conclusion):
			return 0
		case check.Status != "COMPLETED" && check.Conclusion == "":
			return 1
		case check.Conclusion == "SUCCESS":
			return 2
		default:
			return 3
		}
	}
	checks := append([]domain.CheckSnapshot(nil), pr.CheckSnapshots...)
	sort.SliceStable(checks, func(i, j int) bool {
		if rank(checks[i]) != rank(checks[j]) {
			return rank(checks[i]) < rank(checks[j])
		}
		return checks[i].Name < checks[j].Name
	})
	symbols := []struct{ symbol, tone string }{
		{"✗", m.palette().Error}, {"…", m.palette().Warning}, {"✓", m.palette().Success}, {"·", m.palette().Muted},
	}
	muted := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
	lines := make([]string, 0, len(checks))
	for _, check := range checks {
		symbol := symbols[rank(check)]
		result := check.Conclusion
		if result == "" {
			result = check.Status
		}
		line := lipgloss.NewStyle().Foreground(themeColor(symbol.tone)).Bold(true).Render(symbol.symbol) + " " +
			check.Name + "  " + muted.Render(strings.ToLower(result))
		lines = append(lines, ansi.Truncate(line, width, "…"))
	}
	return lines
}

type activityEntry struct {
	at     time.Time
	header string
	body   string
}

func (m Model) activityEntries(pr domain.PullRequest) []activityEntry {
	unread := make(map[string]domain.ActivityKind)
	for _, event := range m.store.Activities {
		if event.PR == pr.Key && !event.Read && event.SubjectID != "" {
			unread[event.SubjectID] = event.Kind
		}
	}
	actor := lipgloss.NewStyle().Foreground(themeColor(m.palette().Accent)).Bold(true)
	muted := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
	dot := func(id string) string {
		if kind, ok := unread[id]; ok {
			return m.unreadDot(kind, pr.State) + " "
		}
		return "  "
	}
	age := func(at time.Time) string {
		return muted.Render(" · " + shortAge(time.Since(at)) + " ago")
	}
	entries := make([]activityEntry, 0)
	for _, comment := range pr.CommentSnapshots {
		entries = append(entries, activityEntry{
			at:     comment.UpdatedAt,
			header: dot(comment.ID) + actor.Render("@"+comment.Actor) + " commented" + age(comment.UpdatedAt),
			body:   comment.Body,
		})
	}
	for _, review := range pr.ReviewSnapshots {
		verb := "approved"
		switch {
		case review.State == "COMMENTED" && review.Body != "":
			verb = "commented"
		case review.State != "APPROVED":
			continue
		}
		entries = append(entries, activityEntry{
			at:     review.SubmittedAt,
			header: dot(review.ID) + actor.Render("@"+review.Actor) + " " + verb + age(review.SubmittedAt),
			body:   review.Body,
		})
	}
	if closed, verb := pr.ClosedAt, "closed"; pr.State == domain.StateClosed || pr.State == domain.StateMerged {
		if pr.State == domain.StateMerged {
			closed, verb = pr.MergedAt, "merged"
		}
		if closed != nil {
			who := "Pull request"
			if pr.ClosedBy != "" {
				who = actor.Render("@" + pr.ClosedBy)
			}
			entries = append(entries, activityEntry{at: *closed, header: "  " + who + " " + verb + " this" + age(*closed)})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].at.After(entries[j].at) })
	return entries
}

func (m Model) previewActivity(pr domain.PullRequest, width int) []string {
	lines, _ := m.activityLayout(pr, width)
	return lines
}

func (m Model) activityLayout(pr domain.PullRequest, width int) ([]string, []int) {
	entries := m.activityEntries(pr)
	unread := m.unreadEvents(pr.Key)
	if len(entries) == 0 && len(unread) == 0 {
		return []string{lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render("No activity yet.")}, nil
	}
	starts := make([]int, 0, len(entries))
	lines := make([]string, 0)
	if len(unread) > 0 {
		heading := lipgloss.NewStyle().Foreground(themeColor(m.palette().Accent)).Bold(true)
		lines = append(lines, heading.Render("New activity"))
		for _, event := range unread {
			lines = append(lines, m.unreadDot(event.Kind, pr.State)+" "+ansi.Truncate(event.Summary, max(1, width-2), "…"))
		}
		if len(entries) > 0 {
			rule := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(strings.Repeat("─", width))
			lines = append(lines, "", rule, lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render("History"))
		}
	}
	for index, entry := range entries {
		if index > 0 || len(unread) > 0 {
			lines = append(lines, "")
		}
		starts = append(starts, len(lines))
		lines = append(lines, ansi.Truncate(entry.header, width, "…"))
		if entry.body != "" {
			lines = append(lines, m.markdown.render(entry.body, max(10, width), m.config.Theme == "catppuccin-latte")...)
		}
	}
	return lines, starts
}

func (m Model) unreadEvents(key domain.PRKey) []domain.Activity {
	events := make([]domain.Activity, 0)
	for _, event := range m.store.Activities {
		if event.PR == key && event.Kind != domain.ActivityNewPR && !event.Read {
			events = append(events, event)
		}
	}
	sort.SliceStable(events, func(i, j int) bool {
		return events[i].DetectedAt.After(events[j].DetectedAt)
	})
	return events
}

func (m Model) footerView() string {
	if m.snackbar != "" {
		colour := m.palette().Success
		if m.snackbarError {
			colour = m.palette().Error
		}
		text := lipgloss.NewStyle().Foreground(themeColor(colour)).Render(m.snackbar)
		if m.refreshing && m.snackbar == "Refreshing…" {
			text += " " + m.spinner.View()
		}
		return ansi.Truncate(text, m.width, "")
	}
	legend := "? settings · help"
	if m.mode == modeRepos || m.mode == modeRepoSearch {
		legend = "/ search · enter open in browser · esc close"
	}
	if m.mode == modeNotifications || m.mode == modeNotificationSearch {
		legend = ""
	}
	return ansi.Truncate(lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted)).Render(legend), m.width, "")
}

var settingsTabs = []string{"Settings", "Account", "Keys"}

func tabIndexAt(titles []string, x int) int {
	position := 0
	for index, title := range titles {
		width := lipgloss.Width(title) + 2
		if x >= position && x < position+width {
			return index
		}
		position += width + 1
	}
	return -1
}

func (m Model) settingsBodyHeight() int {
	return max(1, m.height-4)
}

func (m Model) settingsWindow(total int) int {
	height := m.settingsBodyHeight()
	if m.settings.Tab == 0 {
		return max(0, min(m.settings.Cursor-height/2, total-height))
	}
	return min(m.settings.Scroll[m.settings.Tab], max(0, total-height))
}

func (m Model) settingsView() string {
	lines := m.settingsLines()
	height := m.settingsBodyHeight()
	start := m.settingsWindow(len(lines))
	visible := slices.Clone(lines[start:min(len(lines), start+height)])
	muted := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
	if hidden := len(lines) - start - height; hidden > 0 && len(visible) > 0 {
		visible[len(visible)-1] = muted.Render(fmt.Sprintf("↓ %d more lines", hidden+1))
	}
	legend := "↑↓ select · tab change · ←→ switch tab · enter save · esc cancel"
	if m.settings.Tab != 0 {
		legend = "↑↓ scroll · ←→ switch tab · enter save · esc cancel"
	}
	bottom := muted.Render(legend)
	if m.settings.Editing {
		bottom = lipgloss.NewStyle().Foreground(themeColor(m.palette().Accent)).Render("exclude (comma separated regexes): " + m.settings.Input + "█")
		if m.settings.InputErr != "" {
			bottom += "  " + lipgloss.NewStyle().Foreground(themeColor(m.palette().Error)).Render(m.settings.InputErr)
		}
	}
	return m.tabBar(settingsTabs, m.settings.Tab, func(int) bool { return true }) +
		fitBlock(strings.Join(visible, "\n"), m.width, height) + "\n\n" +
		ansi.Truncate(bottom, m.width, "")
}

func excludeLabel(pattern string) string {
	if pattern == "" {
		return "None"
	}
	return "pattern"
}

func (m Model) settingsLines() []string {
	switch m.settings.Tab {
	case 1:
		return m.accountLines()
	case 2:
		return strings.Split(m.keysView(), "\n")
	}
	entries := [][2]string{
		{"Refresh interval", m.settings.Refresh},
		{"History window", historyLabel(m.settings.History)},
		{"Icons", m.settings.IconMode},
		{"Show preview", boolLabel(m.settings.ShowPreview)},
		{"Color scheme", m.settings.Theme},
		{"Group by repository", boolLabel(m.settings.Grouped)},
		{"Exclude", excludeLabel(m.settings.Exclude)},
	}
	const labelWidth = 22
	const valueWidth = 14
	palette := m.palette()
	muted := lipgloss.NewStyle().Foreground(themeColor(palette.Muted))
	rows := make([]string, len(entries))
	for index, entry := range entries {
		if index == m.settings.Cursor {
			value := "‹ " + fitLine(entry[1], valueWidth) + " ›"
			rows[index] = lipgloss.NewStyle().Bold(true).Foreground(themeColor(palette.Text)).Background(themeColor(palette.Highlight)).
				Render("› " + fitLine(entry[0], labelWidth) + value)
		} else {
			rows[index] = "  " + muted.Render(fitLine(entry[0], labelWidth)) + "  " + lipgloss.NewStyle().Foreground(themeColor(palette.Accent)).Render(entry[1])
		}
	}
	return rows
}

func (m Model) keysView() string {
	groups := []struct {
		title string
		keys  [][2]string
	}{
		{"Tabs", [][2]string{
			{"← → / h l", "previous / next tab · in preview: section"},
			{"1 2 3", "go to tab"},
		}},
		{"Navigation", [][2]string{
			{"↑ ↓ / k j", "move selection · in preview: scroll"},
			{"gg / G", "top / bottom"},
			{"Tab / Shift+Tab", "next / previous pane"},
			{"Mouse", "click to select · wheel to scroll"},
		}},
		{"Actions", [][2]string{
			{"Enter", "open PR in browser · in checks: first failing check"},
			{"y", "copy PR URL to clipboard"},
			{"a", "mark selected PR as read"},
			{"A", "mark everything as read"},
			{"d", "dismiss PR until you are mentioned"},
			{"r", "refresh now"},
		}},
		{"View", [][2]string{
			{"/", "filter · Esc clears"},
			{"s", "open only / all states"},
			{"b", "group PRs by repository"},
			{"p", "toggle preview"},
			{"z", "your repositories · Enter opens in browser"},
			{"n", "last 20 notifications · / filters · Enter opens in browser"},
			{"n / N", "in preview activity: next / previous comment"},
			{"?", "settings and help"},
			{"q / Ctrl+c", "quit"},
		}},
	}
	keyWidth := 0
	for _, group := range groups {
		for _, key := range group.keys {
			keyWidth = max(keyWidth, lipgloss.Width(key[0]))
		}
	}
	keyStyle := lipgloss.NewStyle().Foreground(themeColor(m.palette().Accent))
	groupStyle := lipgloss.NewStyle().Foreground(themeColor(m.palette().Muted))
	lines := make([]string, 0)
	for index, group := range groups {
		if index > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, groupStyle.Render(group.title))
		for _, key := range group.keys {
			lines = append(lines, keyStyle.Render(fitLine(key[0], keyWidth))+"  "+key[1])
		}
	}
	dots := []struct {
		kind    domain.ActivityKind
		state   domain.PRState
		meaning string
	}{
		{domain.ActivityComment, "", "new comment"},
		{domain.ActivityCheck, "", "check failing or passing again"},
		{domain.ActivityReview, "", "new review"},
		{domain.ActivityRequest, "", "review requested"},
		{domain.ActivityLifecycle, domain.StateMerged, "pull request merged"},
		{domain.ActivityLifecycle, domain.StateClosed, "pull request closed"},
		{domain.ActivityHeadCommit, "", "new commit"},
	}
	lines = append(lines, "", groupStyle.Render("Notifications"))
	for _, dot := range dots {
		lines = append(lines, m.unreadDot(dot.kind, dot.state)+strings.Repeat(" ", max(keyWidth-1, 0))+"  "+dot.meaning)
	}
	return strings.Join(lines, "\n")
}

func (m Model) accountLines() []string {
	lines := []string{
		fmt.Sprintf("@%s · %s", m.store.Account.Login, m.store.Account.Host),
		fmt.Sprintf("%d discovered organizations", len(m.organizations)), "",
	}
	if m.orgsRequested && m.organizations == nil {
		lines[1] = "Loading organizations…"
	}
	for _, organization := range m.organizations {
		source := make([]string, 0, 2)
		if organization.ViaMembership {
			source = append(source, "membership")
		}
		if organization.ViaRepository {
			source = append(source, fmt.Sprintf("%d repos", organization.RepositoryAccess))
		}
		lines = append(lines, fmt.Sprintf("• %s (%s)", organization.Login, strings.Join(source, ", ")))
	}
	return lines
}

func (m Model) unreadActivity(key domain.PRKey) (domain.ActivityKind, map[domain.ActivityKind]bool) {
	var latest domain.Activity
	kinds := make(map[domain.ActivityKind]bool)
	for _, event := range m.store.Activities {
		if event.PR != key || event.Read || event.Kind == domain.ActivityNewPR {
			continue
		}
		kinds[event.Kind] = true
		if latest.Kind == "" || event.DetectedAt.After(latest.DetectedAt) {
			latest = event
		}
	}
	return latest.Kind, kinds
}

func (m Model) activityColor(kind domain.ActivityKind, state domain.PRState) color.Color {
	switch kind {
	case domain.ActivityComment:
		return themeColor(m.palette().Accent)
	case domain.ActivityCheck:
		return themeColor(m.palette().Warning)
	case domain.ActivityReview:
		return themeColor(m.palette().Success)
	case domain.ActivityRequest:
		return themeColor(m.palette().AccentDim)
	case domain.ActivityNewPR:
		return themeColor(m.palette().AccentDim)
	case domain.ActivityLifecycle:
		switch state {
		case domain.StateMerged:
			return lipgloss.Color("#A371F7")
		case domain.StateClosed:
			return lipgloss.Color("#F85149")
		}
		return themeColor(m.palette().Text)
	default:
		return themeColor(m.palette().Text)
	}
}

func (m Model) unreadDot(kind domain.ActivityKind, state domain.PRState) string {
	dot := "●"
	if m.config.IconMode == "ascii" {
		dot = "*"
	}
	return lipgloss.NewStyle().Foreground(m.activityColor(kind, state)).Render(dot)
}

func (m Model) stateIcon(pr domain.PullRequest) string {
	var icon string
	color := lipgloss.Color("#B0B0B0")
	if pr.State == domain.StateMerged {
		icon, color = "", lipgloss.Color("#A371F7")
	} else if pr.State == domain.StateClosed {
		icon, color = "", lipgloss.Color("#F85149")
	} else if pr.Draft {
		icon = "◌"
	} else if pr.Approved() {
		icon, color = "", lipgloss.Color("#3FB950")
	} else if pr.ReviewDecision == domain.ReviewChangesRequested {
		icon, color = "", lipgloss.Color("#D29922")
	} else {
		icon = ""
	}
	if m.config.IconMode == "ascii" {
		switch pr.State {
		case domain.StateMerged:
			icon = "M"
		case domain.StateClosed:
			icon = "X"
		default:
			icon = "o"
		}
	}
	return lipgloss.NewStyle().Foreground(color).Render(icon)
}

func (m Model) stateColor(pr domain.PullRequest) color.Color {
	if pr.State == domain.StateMerged {
		return themeColor(m.palette().AccentDim)
	}
	if pr.State == domain.StateClosed {
		return themeColor(m.palette().Error)
	}
	if pr.Draft {
		return themeColor(m.palette().Muted)
	}
	if pr.Approved() {
		return themeColor(m.palette().Success)
	}
	if pr.ReviewDecision == domain.ReviewChangesRequested {
		return themeColor(m.palette().Warning)
	}
	return themeColor(m.palette().Accent)
}

func checkCount(value domain.CheckSummary) string {
	if !value.Available {
		return ""
	}
	if value.Failed > 0 {
		return fmt.Sprintf("%d", value.Failed)
	}
	if value.Pending > 0 {
		return fmt.Sprintf("%d", value.Pending)
	}
	return fmt.Sprintf("%d", value.Passed)
}

func commentCell(count int) string {
	if count == 0 {
		return ""
	}
	return fmt.Sprintf("%d", count)
}

func checkSymbol(value domain.CheckSummary) string {
	if !value.Available {
		return "◌"
	}
	if value.Failed > 0 {
		return "✗"
	}
	if value.Pending > 0 {
		return "◷"
	}
	return "✓"
}

func (m Model) coloredCheck(value domain.CheckSummary) string {
	symbol := checkSymbol(value)
	tone := themeColor(m.palette().Muted)
	if value.Available && value.Failed > 0 {
		tone = themeColor(m.palette().Error)
	} else if value.Available && value.Pending == 0 {
		tone = themeColor(m.palette().Success)
	} else if value.Available {
		tone = themeColor(m.palette().Warning)
	}
	return lipgloss.NewStyle().Foreground(tone).Bold(true).Render(symbol)
}

func historyLabel(value string) string {
	switch value {
	case "24h":
		return "Last 1 day"
	case "168h":
		return "Last 7 days"
	case "720h":
		return "Last 30 days"
	case "2160h":
		return "Last 90 days"
	default:
		return value
	}
}

func boolLabel(value bool) string {
	if value {
		return "On"
	}
	return "Off"
}

func tabLabel(tab domain.Tab) string {
	switch tab {
	case domain.TabMine:
		return "my PRs"
	case domain.TabReview:
		return "review"
	case domain.TabMentions:
		return "mentions"
	default:
		return "Pull Requests"
	}
}

func shortAge(value time.Duration) string {
	if value < time.Minute {
		return fmt.Sprintf("%ds", max(0, int(value.Seconds())))
	}
	if value < time.Hour {
		return fmt.Sprintf("%dm", int(value.Minutes()))
	}
	if value < 24*time.Hour {
		return fmt.Sprintf("%dh", int(value.Hours()))
	}
	return fmt.Sprintf("%dd", int(value.Hours()/24))
}

func fitLine(value string, width int) string {
	value = ansi.Truncate(value, width, "…")
	padding := max(0, width-ansi.StringWidth(value))
	return value + strings.Repeat(" ", padding)
}

func centerCell(value string, width int) string {
	value = ansi.Truncate(value, width, "…")
	padding := max(0, width-ansi.StringWidth(value))
	left := padding / 2
	return strings.Repeat(" ", left) + value + strings.Repeat(" ", padding-left)
}

func fitBlock(value string, width, height int) string {
	lines := strings.Split(value, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	for index := range lines {
		lines[index] = fitLine(lines[index], width)
	}
	return strings.Join(lines, "\n")
}
