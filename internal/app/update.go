// Package app implements the root reducer; only Update mutates state.
// FEATURE: Application Runtime
package app

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/gennaro-tedesco/gh-glance/internal/config"
	"github.com/gennaro-tedesco/gh-glance/internal/domain"
	ghapi "github.com/gennaro-tedesco/gh-glance/internal/github"
	"github.com/gennaro-tedesco/gh-glance/internal/store"
	"github.com/gennaro-tedesco/gh-glance/internal/ui"
)

func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	next, command := m.update(message)
	model := next.(Model)
	commands := []tea.Cmd{command, model.requestClosedBy(), model.requestSelectedDescription()}
	if model.loadingDescriptions() && !model.spinning {
		model.spinning = true
		commands = append(commands, model.spinner.Tick)
	}
	return model, tea.Batch(commands...)
}

func (m *Model) requestClosedBy() tea.Cmd {
	if m.client == nil || !m.previewVisible {
		return nil
	}
	pr, ok := m.selectedPR()
	if !ok || pr.State == domain.StateOpen || pr.ClosedBy != "" || m.closedByRequested[pr.Key] {
		return nil
	}
	if m.closedByRequested == nil {
		m.closedByRequested = make(map[domain.PRKey]bool)
	}
	m.closedByRequested[pr.Key] = true
	return loadClosedBy(m.client, pr.Key)
}

func (m Model) update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case spinner.TickMsg:
		if !m.loadingDescriptions() {
			m.spinning = false
			return m, nil
		}
		var command tea.Cmd
		m.spinner, command = m.spinner.Update(msg)
		return m, command
	case descriptionsLoadedMsg:
		bodies := make(map[domain.PRKey]string, len(msg.bodies))
		for _, key := range msg.keys {
			body, ok := msg.bodies[key.NodeID]
			if msg.err != nil || !ok {
				m.descriptionRequests[key] = descriptionFailed
				continue
			}
			delete(m.descriptionRequests, key)
			bodies[key] = body
		}
		if msg.err != nil {
			m.lastError = msg.err
			return m, nil
		}
		m.store.SetDescriptions(bodies)
		if !m.noCache && m.cachePath != "" {
			return m, saveCache(m.cachePath, m.store)
		}
		return m, nil
	case closedByLoadedMsg:
		if msg.err != nil {
			m.lastError = msg.err
			return m, nil
		}
		pr, exists := m.store.Entities[msg.key]
		if !exists || msg.login == "" {
			return m, nil
		}
		pr.ClosedBy = msg.login
		m.store.Entities[msg.key] = pr
		if !m.noCache && m.cachePath != "" {
			return m, saveCache(m.cachePath, m.store)
		}
		return m, nil
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case identityLoadedMsg:
		if msg.err != nil {
			m.lastError, m.status = msg.err, "Authentication failed"
			return m, nil
		}
		m.store = store.New(msg.account)
		m.status = "Authenticated"
		commands := []tea.Cmd{loadOrganizations(m.client), m.beginRefresh()}
		if !m.noCache {
			path, err := store.CachePath(msg.account)
			if err == nil {
				m.cachePath = path
				commands = append(commands, loadCache(path, msg.account))
			}
		}
		return m, tea.Batch(commands...)
	case cacheLoadedMsg:
		if msg.err == nil && !m.store.Baseline {
			m.store = msg.state
			m.status = "Loaded cache · refreshing…"
		}
		return m, nil
	case organizationsLoadedMsg:
		if msg.err != nil {
			m.lastError = msg.err
		} else {
			m.organizations = msg.values
		}
		return m, nil
	case refreshTabResultMsg:
		if msg.generation != m.generation {
			return m, nil
		}
		var prefetch tea.Cmd
		if msg.err != nil {
			m.lastError = msg.err
			m.refreshHadError = true
			m.status = fmt.Sprintf("%s failed · loading remaining tabs…", msg.tab)
		} else {
			selected, _ := m.selectedPR()
			m.applyTabDiscovery(msg.tab, msg.result)
			m.reconcile(selected.Key)
			prefetch = m.requestDescriptions(m.store.Tabs[msg.tab])
			m.refreshAnySuccess = true
			if !m.refreshBaseline && m.refreshIndex < len(m.refreshOrder)-1 {
				m.store.Baseline = false
			}
			m.status = fmt.Sprintf("%s loaded · refreshing remaining tabs…", msg.tab)
		}
		m.refreshIndex++
		if m.refreshIndex < len(m.refreshOrder) {
			return m, tea.Batch(prefetch, m.refreshCurrentTab())
		}
		m.refreshing = false
		if m.refreshAnySuccess {
			m.store.Baseline = true
		}
		nextInterval := m.interval()
		if m.refreshHadError {
			m.status = "Refresh partially failed · showing available data"
			nextInterval = min(nextInterval*2, 15*time.Minute)
		} else {
			m.lastError = nil
			m.status = fmt.Sprintf("Synced · rate %d remaining", msg.result.Rate.Remaining)
			if msg.result.Rate.Remaining < 100 && msg.result.Rate.ResetAt.After(time.Now()) {
				nextInterval = time.Until(msg.result.Rate.ResetAt) + time.Minute
			}
		}
		m.timerGeneration++
		commands := []tea.Cmd{prefetch, schedule(nextInterval, m.timerGeneration)}
		if !m.noCache && m.cachePath != "" && m.refreshAnySuccess {
			commands = append(commands, saveCache(m.cachePath, m.store))
		}
		if !m.refreshQueued {
			if command := m.beginHydration(); command != nil {
				commands = append(commands, command)
			}
		}
		if m.refreshQueued {
			m.refreshQueued = false
			commands = append(commands, m.beginRefresh())
		}
		return m, tea.Batch(commands...)
	case detailLoadedMsg:
		if msg.generation != m.generation {
			return m, nil
		}
		if msg.err != nil {
			m.lastError = msg.err
		} else {
			baseline := m.store.Baseline
			if !m.refreshBaseline {
				m.store.Baseline = false
			}
			m.store.MergeDetails(msg.items, time.Now())
			m.store.Baseline = baseline
			if m.details == nil {
				m.details = make(map[domain.PRKey]domain.PullRequest)
			}
			for _, item := range msg.items {
				m.details[item.Key] = item
			}
		}
		m.hydrationIndex++
		if m.hydrationIndex < len(m.hydrationQueue) {
			return m, hydrate(m.client, m.hydrationQueue[m.hydrationIndex], m.generation)
		}
		if !m.noCache && m.cachePath != "" {
			return m, saveCache(m.cachePath, m.store)
		}
		return m, nil
	case tickMsg:
		if msg.generation != m.timerGeneration {
			return m, nil
		}
		return m, m.beginRefresh()
	case configSavedMsg:
		if msg.err != nil {
			m.lastError = msg.err
			return m, nil
		}
		m.config = msg.value
		m.previewVisible = msg.value.ShowPreview
		m.timerGeneration++
		m.status = "Settings saved"
		return m, tea.Batch(schedule(m.interval(), m.timerGeneration), m.beginRefresh())
	case cacheSavedMsg:
		if msg.err != nil {
			m.lastError = msg.err
		}
		return m, nil
	case browserOpenedMsg:
		if msg.err != nil {
			m.lastError = msg.err
		}
		return m, nil
	}

	if mouse, isMouse := message.(tea.MouseMsg); isMouse {
		return m.updateMouse(mouse)
	}
	key, isKey := message.(tea.KeyPressMsg)
	if !isKey {
		return m, nil
	}
	if m.mode == modeSettings {
		return m.updateSettings(key)
	}
	if m.mode == modeSearch {
		return m.updateSearch(key)
	}
	if m.mode == modeConfirmAll {
		if key.String() == "y" {
			m.store.AcknowledgeAll()
			m.mode = modeNormal
			return m, m.persist()
		}
		if key.String() == "n" || key.String() == "esc" || key.String() == "enter" {
			m.mode = modeNormal
		}
		return m, nil
	}
	return m.updateNormal(key)
}

func (m *Model) applyTabDiscovery(tab domain.Tab, result ghapi.TabDiscovery) {
	discovery := ghapi.Discovery{FinishedAt: time.Now(), Rate: result.Rate}
	for candidate := domain.Tab(0); candidate < domain.TabCount; candidate++ {
		discovery.Total[candidate] = m.store.Total[candidate]
		discovery.Partial[candidate] = m.store.Partial[candidate]
		for _, key := range m.store.Tabs[candidate] {
			if pr, exists := m.store.Entities[key]; exists {
				discovery.ByTab[candidate] = append(discovery.ByTab[candidate], pr)
			}
		}
	}
	discovery.ByTab[tab] = result.Items
	discovery.Total[tab] = result.Total
	discovery.Partial[tab] = result.Partial
	m.store.Apply(discovery, discovery.FinishedAt)
}

func (m Model) updateSettings(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	pendingG := m.pendingG
	m.pendingG = false
	switch key.String() {
	case "g":
		if pendingG {
			m.settings.Cursor = 0
		} else {
			m.pendingG = true
		}
	case "G":
		m.settings.Cursor = 4
	case "esc":
		m.mode, m.settings = modeNormal, nil
		return m, nil
	case "up", "k":
		m.settings.Cursor = max(0, m.settings.Cursor-1)
	case "down", "j":
		m.settings.Cursor = min(4, m.settings.Cursor+1)
	case "left", "h", "right", "l", "space":
		switch m.settings.Cursor {
		case 0:
			m.settings.Refresh = nextRefresh(m.settings.Refresh, key.String() == "left" || key.String() == "h")
		case 1:
			m.settings.History = nextHistory(m.settings.History, key.String() == "left" || key.String() == "h")
		case 2:
			if m.settings.IconMode == "ascii" {
				m.settings.IconMode = "nerd"
			} else {
				m.settings.IconMode = "ascii"
			}
		case 3:
			m.settings.ShowPreview = !m.settings.ShowPreview
		case 4:
			m.settings.Theme = nextTheme(m.settings.Theme, key.String() == "left" || key.String() == "h")
		}
	case "enter", "s":
		value := m.settings.Config(m.config)
		m.mode, m.settings = modeNormal, nil
		return m, saveConfiguration(m.configPath, value)
	}
	return m, nil
}

func nextRefresh(current string, previous bool) string {
	values := []string{"30s", "60s", "5m"}
	index := 1
	for i, value := range values {
		if value == current {
			index = i
			break
		}
	}
	if previous {
		return values[(index+len(values)-1)%len(values)]
	}
	return values[(index+1)%len(values)]
}

func nextHistory(current string, previous bool) string {
	values := []string{"24h", "168h", "720h", "2160h"}
	index := 1
	for i, value := range values {
		if value == current {
			index = i
			break
		}
	}
	if previous {
		return values[(index+len(values)-1)%len(values)]
	}
	return values[(index+1)%len(values)]
}

func nextTheme(current string, previous bool) string {
	index := 0
	for i, name := range config.ThemeNames {
		if name == current {
			index = i
			break
		}
	}
	if previous {
		return config.ThemeNames[(index+len(config.ThemeNames)-1)%len(config.ThemeNames)]
	}
	return config.ThemeNames[(index+1)%len(config.ThemeNames)]
}

func (m Model) updateSearch(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		if m.filters[m.tab] == "" {
			m.mode = modeNormal
		} else {
			m.filters[m.tab] = ""
			m.selected[m.tab] = 0
		}
	case "enter":
		m.mode = modeNormal
	case "backspace":
		value := []rune(m.filters[m.tab])
		if len(value) > 0 {
			m.filters[m.tab] = string(value[:len(value)-1])
			m.selected[m.tab] = 0
		}
	default:
		if key.Key().Text != "" {
			m.filters[m.tab] += key.Key().Text
			m.selected[m.tab] = 0
		}
	}
	return m, nil
}

func (m Model) updateNormal(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	pendingG := m.pendingG
	m.pendingG = false
	switch key.String() {
	case "g":
		if pendingG {
			m.jump(false)
		} else {
			m.pendingG = true
		}
	case "G":
		m.jump(true)
	case "ctrl+c", "q":
		return m, tea.Quit
	case "1", "2", "3":
		m.tab = domain.Tab(int(key.String()[0] - '1'))
		m.focus = 0
	case "left", "h":
		if m.focus == 1 {
			m.selectPreviewSection(m.previewSection - 1)
		} else if m.tab > 0 {
			m.tab--
		}
	case "right", "l":
		if m.focus == 1 {
			m.selectPreviewSection(m.previewSection + 1)
		} else if m.tab < domain.TabCount-1 {
			m.tab++
		}
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "tab", "ctrl+n":
		m.cycleFocus(1)
	case "shift+tab":
		m.cycleFocus(-1)
	case "/":
		m.mode = modeSearch
	case "r":
		return m, m.beginRefresh()
	case "z":
		m.feedVisible = !m.feedVisible
		if !m.feedVisible && m.focus == 2 {
			m.focus = 0
		}
	case "p":
		m.previewVisible = !m.previewVisible
		if !m.previewVisible && m.focus == 1 {
			m.focus = 0
		}
	case "s":
		m.showAllStates = !m.showAllStates
		m.selected[m.tab] = 0
		return m, m.beginRefresh()
	case "?":
		m.mode = modeSettings
		m.settings = ui.NewSettings(m.config, m.width, m.height)
		return m, nil
	case "a":
		if m.focus == 2 {
			if event, ok := m.selectedActivity(); ok {
				m.store.Acknowledge(event.ID)
			}
		} else if pr, ok := m.selectedPR(); ok {
			m.store.AcknowledgePR(pr.Key)
		}
		return m, m.persist()
	case "A":
		m.mode = modeConfirmAll
	case "enter":
		if m.focus == 2 {
			m.selectActivity()
			return m, nil
		}
		if pr, ok := m.selectedPR(); ok {
			return m, openURL(pr.URL)
		}
	case "o":
		if event, ok := m.selectedActivity(); ok && m.focus == 2 {
			return m, openURL(event.URL)
		}
	case "esc":
		m.filters[m.tab] = ""
	}
	return m, nil
}

func (m Model) updateMouse(message tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := message.Mouse()
	if m.mode == modeSettings {
		return m.updateSettingsMouse(message)
	}
	switch message.(type) {
	case tea.MouseWheelMsg:
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.move(-1)
		case tea.MouseWheelDown:
			m.move(1)
		}
	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft {
			return m, nil
		}
		if mouse.Y == 0 {
			m.selectTabAt(mouse.X)
		} else {
			m.selectRowAt(mouse.X, mouse.Y)
		}
	}
	return m, nil
}

func (m *Model) selectTabAt(x int) {
	position := 0
	for tab := domain.Tab(0); tab < domain.TabCount; tab++ {
		width := lipgloss.Width(m.tabTitle(tab)) + 2
		if x >= position && x < position+width {
			m.tab, m.focus = tab, 0
			return
		}
		position += width + 1
	}
}

func (m Model) updateSettingsMouse(message tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := message.Mouse()
	switch message.(type) {
	case tea.MouseWheelMsg:
		switch mouse.Button {
		case tea.MouseWheelUp:
			return m.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyUp}))
		case tea.MouseWheelDown:
			return m.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
		}
	case tea.MouseClickMsg:
		row := mouse.Y - 2
		if mouse.Button != tea.MouseLeft || row < 0 || row > 4 {
			return m, nil
		}
		if row == m.settings.Cursor {
			return m.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight}))
		}
		m.settings.Cursor = row
	}
	return m, nil
}

func (m *Model) selectRowAt(x, y int) {
	leftWidth, _, gutterWidth, bodyHeight := m.paneSizes()
	bodyTop := lipgloss.Height(m.tabsView()) - 1
	if x >= leftWidth {
		if m.previewVisible {
			m.focus = 1
			width, _ := m.previewSize()
			m.selectPreviewLabelAt(x-leftWidth-gutterWidth-1, y-bodyTop, width)
		}
		return
	}
	if m.feedVisible {
		m.selectActivityAt(y-bodyTop, bodyHeight)
		return
	}
	filterHeight := lipgloss.Height(m.filterView(leftWidth))
	listTop := bodyTop + filterHeight + 2
	keys := m.filtered(m.tab)
	if y < listTop || len(keys) == 0 {
		return
	}
	visible := max(1, (bodyHeight-filterHeight-2)/prRowHeight)
	start := windowStart(min(m.selected[m.tab], len(keys)-1), visible)
	row := (y - listTop) / prRowHeight
	if row < visible && start+row < len(keys) {
		m.selected[m.tab], m.focus = start+row, 0
	}
}

func (m *Model) selectPreviewLabelAt(x, y, width int) {
	pr, ok := m.selectedPR()
	if !ok || y != lipgloss.Height(m.previewHeader(pr, width))+1 {
		return
	}
	position := 0
	for index, label := range m.previewLabels(pr) {
		labelWidth := lipgloss.Width(label)
		if x >= position && x < position+labelWidth {
			m.selectPreviewSection(index)
			return
		}
		position += labelWidth + 3
	}
}

func (m *Model) selectActivityAt(y, bodyHeight int) {
	events := m.store.SortedActivities()
	if y < 2 || len(events) == 0 {
		return
	}
	visible := max(1, (bodyHeight-2)/2)
	start := windowStart(min(m.activity, len(events)-1), visible)
	row := (y - 2) / 2
	if row < visible && start+row < len(events) {
		m.activity, m.focus = start+row, 2
	}
}

func (m *Model) selectPreviewSection(section int) {
	m.previewSection = min(max(0, section), len(previewSections)-1)
	m.previewScroll = 0
}

func (m *Model) scrollPreview(delta int) {
	pr, ok := m.selectedPR()
	if !ok {
		return
	}
	width, height := m.previewSize()
	_, body, available := m.previewLayout(pr, width, height)
	scroll := m.currentPreviewScroll(pr.Key)
	m.previewScroll = min(max(0, scroll+delta), max(0, len(body)-available))
	m.previewScrollKey = pr.Key
}

func (m *Model) jump(bottom bool) {
	if m.focus == 1 {
		delta := -1 << 30
		if bottom {
			delta = 1 << 30
		}
		m.scrollPreview(delta)
		return
	}
	if m.focus == 2 {
		m.activity = 0
		if bottom {
			m.activity = max(0, len(m.store.Activities)-1)
		}
		return
	}
	m.selected[m.tab] = 0
	if bottom {
		m.selected[m.tab] = max(0, len(m.filtered(m.tab))-1)
	}
}

func (m *Model) move(delta int) {
	if m.focus == 1 {
		m.scrollPreview(delta)
		return
	}
	if m.focus == 2 {
		m.activity = min(max(0, m.activity+delta), max(0, len(m.store.Activities)-1))
		return
	}
	keys := m.filtered(m.tab)
	m.selected[m.tab] = min(max(0, m.selected[m.tab]+delta), max(0, len(keys)-1))
}

func (m *Model) cycleFocus(delta int) {
	focuses := []int{0}
	if m.previewVisible {
		focuses = append(focuses, 1)
	}
	if m.feedVisible {
		focuses = append(focuses, 2)
	}
	current := 0
	for index, focus := range focuses {
		if focus == m.focus {
			current = index
			break
		}
	}
	m.focus = focuses[(current+delta+len(focuses))%len(focuses)]
}

func (m *Model) selectActivity() {
	event, ok := m.selectedActivity()
	if !ok {
		return
	}
	m.selectPreviewSection(2)
	for tab := domain.Tab(0); tab < domain.TabCount; tab++ {
		for _, key := range m.filtered(tab) {
			if key == event.PR {
				m.tab = tab
				m.reconcile(key)
				m.focus = 1
				return
			}
		}
	}
	m.focus = 1
}

func (m Model) persist() tea.Cmd {
	if m.noCache || m.cachePath == "" {
		return nil
	}
	return saveCache(m.cachePath, m.store)
}

func ignorableCacheError(err error) bool {
	return errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "cache account mismatch")
}
