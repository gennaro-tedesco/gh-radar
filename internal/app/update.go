// Package app implements the root reducer; only Update mutates state.
// FEATURE: Application Runtime
package app

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/gennaro-tedesco/gh-radar/internal/config"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
	"github.com/gennaro-tedesco/gh-radar/internal/store"
	"github.com/gennaro-tedesco/gh-radar/internal/ui"
)

func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	next, command := m.update(message)
	model := next.(Model)
	pr, selected := model.selectedPR()
	commands := []tea.Cmd{command, model.requestClosedBy(pr, selected), model.requestSelectedDescription(pr, selected), model.requestSelectedReadme(), model.flushCache()}
	if model.animating() && !model.spinning {
		model.spinning = true
		commands = append(commands, model.spinner.Tick)
	}
	return model, tea.Batch(commands...)
}

func (m *Model) flushCache() tea.Cmd {
	if !m.cacheDirty || m.refreshing || m.hydrationIndex < len(m.hydrationQueue) {
		return nil
	}
	m.cacheDirty = false
	return m.persist()
}

func (m *Model) requestClosedBy(pr domain.PullRequest, ok bool) tea.Cmd {
	if m.client == nil || !m.previewVisible {
		return nil
	}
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
		if !m.animating() {
			m.spinning = false
			return m, nil
		}
		var command tea.Cmd
		m.spinner, command = m.spinner.Update(msg)
		return m, command
	case notificationsLoadedMsg:
		m.notificationsFetching, m.notificationsLoading = false, false
		m.notificationsErr = msg.err
		if msg.err != nil {
			return m, m.showError("Notifications could not be loaded", msg.err)
		}
		m.notifications, m.notificationsLoaded = msg.values, true
		bodies := make(map[domain.PRKey]string, len(msg.values))
		for _, value := range msg.values {
			if body, ok := msg.bodies[value.PR.Key.NodeID]; ok {
				bodies[value.PR.Key] = body
			}
		}
		m.store.SetDescriptions(bodies)
		m.notificationIndex = min(m.notificationIndex, max(0, len(m.notifications)-1))
		return m, nil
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
		m.cacheDirty = true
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
		m.cacheDirty = true
		return m, nil
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case identityLoadedMsg:
		if msg.err != nil {
			m.lastError, m.status = msg.err, "Authentication failed"
			return m, m.showError("Authentication failed", msg.err)
		}
		m.store = store.New(msg.account)
		m.status = "Authenticated"
		commands := []tea.Cmd{m.beginRefresh(), m.requestRepositories()}
		if !m.noCache {
			path, err := store.CachePath(msg.account)
			if err == nil {
				m.cachePath = path
				commands = append(commands, loadCache(path, msg.account))
			}
		}
		return m, tea.Batch(commands...)
	case cacheLoadedMsg:
		if msg.err != nil && !ignorableCacheError(msg.err) {
			m.lastError = msg.err
			return m, m.showError("Cache could not be loaded", msg.err)
		}
		if msg.err != nil {
			return m, nil
		}
		fresh := m.store.Repositories
		if !m.store.Baseline {
			m.store = msg.state
			m.status = "Loaded cache · refreshing…"
		}
		if m.reposLoaded {
			m.store.Repositories = fresh
		} else {
			m.store.Repositories = msg.state.Repositories
			m.reposLoaded = len(msg.state.Repositories) > 0
		}
		return m, nil
	case organizationsLoadedMsg:
		if msg.err != nil {
			m.lastError = msg.err
			m.orgsRequested = false
			return m, m.showError("Organizations could not be loaded", msg.err)
		}
		m.organizations = msg.values
		return m, nil
	case repositoriesLoadedMsg:
		if msg.err != nil {
			m.reposErr = msg.err
			m.reposRequested = false
			return m, m.showError("Repositories could not be loaded", msg.err)
		}
		current, selected := m.selectedRepository()
		login := m.store.Account.Login
		slices.SortStableFunc(msg.values, func(a, b domain.Repository) int {
			if (a.Owner == login) != (b.Owner == login) {
				if a.Owner == login {
					return -1
				}
				return 1
			}
			return strings.Compare(strings.ToLower(a.FullName), strings.ToLower(b.FullName))
		})
		m.store.Repositories, m.reposLoaded, m.reposErr = msg.values, true, nil
		m.cacheDirty = true
		if selected {
			for index, repository := range m.filteredRepositories() {
				if repository.FullName == current.FullName {
					m.repoSelected = index
					break
				}
			}
		}
		return m, nil
	case readmeLoadedMsg:
		if m.readmes == nil {
			m.readmes = make(map[string]string)
		}
		switch {
		case msg.err != nil:
			m.readmes[msg.repository] = "_README could not be loaded._"
		case msg.body == "":
			m.readmes[msg.repository] = "_No README._"
		default:
			m.readmes[msg.repository] = msg.body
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
			prefetch = m.showError(fmt.Sprintf("%s could not be loaded", msg.tab), msg.err)
		} else if msg.state == m.queryState(msg.tab) {
			selected, _ := m.selectedPR()
			m.store.Apply(msg.tab, msg.result.Items, msg.result.Total, msg.result.Partial, time.Now())
			m.reconcile(selected.Key)
			prefetch = m.requestDescriptions(m.store.Tabs[msg.tab])
			m.refreshAnySuccess = true
			m.status = fmt.Sprintf("%s loaded · refreshing remaining tabs…", msg.tab)
		}
		m.refreshIndex++
		if m.refreshIndex < len(m.refreshOrder) {
			return m, tea.Batch(prefetch, m.refreshCurrentTab())
		}
		m.refreshing = false
		if m.refreshAnySuccess {
			m.store.Baseline = true
			m.store.Prune()
			m.cacheDirty = true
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
	case scopeLoadedMsg:
		if msg.state != m.queryState(msg.tab) {
			return m, nil
		}
		m.scopeLoading[msg.tab] = false
		if msg.err != nil {
			m.lastError = msg.err
			m.status = fmt.Sprintf("%s failed", msg.tab)
			return m, m.showError(fmt.Sprintf("%s could not be loaded", msg.tab), msg.err)
		}
		selected, _ := m.selectedPR()
		m.store.Apply(msg.tab, msg.result.Items, msg.result.Total, msg.result.Partial, time.Now())
		m.reconcile(selected.Key)
		m.cacheDirty = true
		m.status = fmt.Sprintf("%s loaded", msg.tab)
		return m, m.requestDescriptions(m.store.Tabs[msg.tab])
	case dismissedLoadedMsg:
		if m.scopes[msg.tab] != scopeDismissed {
			return m, nil
		}
		m.scopeLoading[msg.tab] = false
		if msg.err != nil {
			m.lastError = msg.err
			m.status = "Dismissed failed"
			return m, m.showError("Dismissed could not be loaded", msg.err)
		}
		selected, _ := m.selectedPR()
		m.store.Remember(msg.items)
		m.reconcile(selected.Key)
		m.cacheDirty = true
		m.status = "Dismissed loaded"
		return m, nil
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
			if m.hydrated == nil {
				m.hydrated = make(map[domain.PRKey]hydrationMark)
			}
			bodies := make(map[domain.PRKey]string, len(msg.bodies))
			for _, item := range msg.items {
				m.hydrated[item.Key] = hydrationMark{updatedAt: item.UpdatedAt, headOID: item.HeadOID}
				if body, ok := msg.bodies[item.Key.NodeID]; ok {
					bodies[item.Key] = body
				}
			}
			m.store.SetDescriptions(bodies)
			m.cacheDirty = true
		}
		m.hydrationIndex++
		if m.hydrationIndex < len(m.hydrationQueue) {
			return m, hydrate(m.client, m.hydrationQueue[m.hydrationIndex], m.generation)
		}
		return m, nil
	case snackbarExpiredMsg:
		if msg.generation == m.snackbarGeneration {
			m.snackbar = ""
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
			return m, m.showError("Settings could not be saved", msg.err)
		}
		m.config = msg.value
		m.previewVisible = msg.value.ShowPreview
		m.groupByRepository = msg.value.GroupByRepository
		m.excludes, _ = config.CompileExclude(msg.value.ExcludePattern)
		m.timerGeneration++
		m.status = "Settings saved"
		return m, tea.Batch(schedule(m.interval(), m.timerGeneration), m.beginRefresh())
	case cacheSavedMsg:
		if msg.err != nil {
			m.lastError = msg.err
			return m, m.showError("Cache could not be saved", msg.err)
		}
		return m, nil
	case browserOpenedMsg:
		if msg.err != nil {
			m.lastError = msg.err
			return m, m.showError("Browser could not be opened", msg.err)
		}
		return m, nil
	}

	if mouse, isMouse := message.(tea.MouseMsg); isMouse {
		return m.updateMouse(mouse)
	}
	if paste, isPaste := message.(tea.PasteMsg); isPaste {
		return m.updatePaste(paste.Content), nil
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
	if m.mode == modeRepos {
		return m.updateRepos(key)
	}
	if m.mode == modeRepoSearch {
		return m.updateRepoSearch(key)
	}
	if m.mode == modeNotifications {
		return m.updateNotifications(key)
	}
	if m.mode == modeNotificationSearch {
		return m.updateNotificationSearch(key)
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

func (m Model) updateSettings(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.settings.Editing {
		return m.updateExcludeInput(key)
	}
	pendingG := m.pendingG
	m.pendingG = false
	switch key.String() {
	case "g":
		if !pendingG {
			m.pendingG = true
		} else if m.settings.Tab == 0 {
			m.settings.Cursor = 0
		} else {
			m.scrollSettings(-1 << 30)
		}
	case "G":
		if m.settings.Tab == 0 {
			m.settings.Cursor = 6
		} else {
			m.scrollSettings(1 << 30)
		}
	case "esc", "?":
		m.mode, m.settings = modeNormal, nil
		return m, nil
	case "left", "h":
		m.settings.Tab = max(0, m.settings.Tab-1)
	case "right", "l":
		m.settings.Tab = min(len(settingsTabs)-1, m.settings.Tab+1)
	case "1", "2", "3":
		m.settings.Tab = int(key.String()[0] - '1')
	case "up", "k":
		if m.settings.Tab == 0 {
			m.settings.Cursor = max(0, m.settings.Cursor-1)
		} else {
			m.scrollSettings(-1)
		}
	case "down", "j":
		if m.settings.Tab == 0 {
			m.settings.Cursor = min(6, m.settings.Cursor+1)
		} else {
			m.scrollSettings(1)
		}
	case "pgup":
		m.scrollSettings(-m.settingsBodyHeight())
	case "pgdown":
		m.scrollSettings(m.settingsBodyHeight())
	case "tab", "shift+tab", "space":
		if m.settings.Tab != 0 {
			break
		}
		switch m.settings.Cursor {
		case 0:
			m.settings.Refresh = nextRefresh(m.settings.Refresh, key.String() == "shift+tab")
		case 1:
			m.settings.History = nextHistory(m.settings.History, key.String() == "shift+tab")
		case 2:
			if m.settings.IconMode == "ascii" {
				m.settings.IconMode = "nerd"
			} else {
				m.settings.IconMode = "ascii"
			}
		case 3:
			m.settings.ShowPreview = !m.settings.ShowPreview
		case 4:
			m.settings.Theme = nextTheme(m.settings.Theme, key.String() == "shift+tab")
		case 5:
			m.settings.Grouped = !m.settings.Grouped
		case 6:
			if m.settings.Exclude != "" {
				m.settings.LastExclude, m.settings.Exclude = m.settings.Exclude, ""
			} else {
				m.settings.Editing, m.settings.Input, m.settings.InputErr = true, m.settings.LastExclude, ""
			}
		}
	case "enter", "s":
		value := m.settings.Config(m.config)
		m.mode, m.settings = modeNormal, nil
		return m, saveConfiguration(m.configPath, value)
	}
	return m, nil
}

func (m Model) updateExcludeInput(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.settings.Editing, m.settings.InputErr = false, ""
	case "enter":
		value := strings.TrimSpace(m.settings.Input)
		if _, err := config.CompileExclude(value); err != nil {
			m.settings.InputErr = err.Error()
			return m, nil
		}
		m.settings.Exclude, m.settings.Editing, m.settings.InputErr = value, false, ""
	case "backspace":
		value := []rune(m.settings.Input)
		if len(value) > 0 {
			m.settings.Input = string(value[:len(value)-1])
		}
		m.settings.InputErr = ""
	default:
		if key.Key().Text != "" {
			m.settings.Input += key.Key().Text
			m.settings.InputErr = ""
		}
	}
	return m, nil
}

func (m Model) updatePaste(text string) Model {
	text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text)
	switch {
	case m.mode == modeSettings && m.settings.Editing:
		m.settings.Input += text
		m.settings.InputErr = ""
	case m.mode == modeSearch:
		m.filters[m.tab] += text
		m.selected[m.tab] = 0
	case m.mode == modeRepoSearch:
		m.repoFilter += text
		m.repoSelected = 0
	case m.mode == modeNotificationSearch:
		m.notificationFilter += text
		m.notificationIndex = 0
	}
	return m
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

func (m Model) updateRepos(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	pendingG := m.pendingG
	m.pendingG = false
	switch key.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.repoFilter == "" {
			m.mode = modeNormal
		} else {
			m.repoFilter = ""
			m.repoSelected = 0
		}
	case "z":
		m.mode = modeNormal
	case "g":
		if pendingG {
			m.repoSelected = 0
		} else {
			m.pendingG = true
		}
	case "G":
		m.repoSelected = max(0, len(m.filteredRepositories())-1)
	case "up", "k":
		m.repoSelected = max(0, m.repoSelected-1)
	case "down", "j":
		m.repoSelected = max(0, min(m.repoSelected+1, len(m.filteredRepositories())-1))
	case "/":
		m.mode = modeRepoSearch
	case "enter":
		if repository, ok := m.selectedRepository(); ok {
			return m, openURL(repository.URL)
		}
	}
	return m, nil
}

func (m Model) updateNotifications(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	pendingG := m.pendingG
	m.pendingG = false
	values := m.filteredNotifications()
	last := max(0, len(values)-1)
	switch key.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.notificationFilter == "" {
			m.mode, m.focus = modeNormal, 0
		} else {
			m.notificationFilter = ""
			m.notificationIndex = 0
		}
	case "n":
		m.mode, m.focus = modeNormal, 0
	case "/":
		m.mode, m.focus = modeNotificationSearch, 0
	case "tab", "ctrl+n":
		m.cycleFocus(1)
	case "shift+tab":
		m.cycleFocus(-1)
	case "left", "h":
		if m.focus == 1 {
			m.selectPreviewSection(m.previewSection - 1)
		}
	case "right", "l":
		if m.focus == 1 {
			m.selectPreviewSection(m.previewSection + 1)
		}
	case "g":
		if !pendingG {
			m.pendingG = true
		} else if m.focus == 1 {
			m.jump(false)
		} else {
			m.notificationIndex = 0
		}
	case "G":
		if m.focus == 1 {
			m.jump(true)
		} else {
			m.notificationIndex = last
		}
	case "up", "k":
		if m.focus == 1 {
			m.scrollPreview(-1)
		} else {
			m.notificationIndex = max(0, m.notificationIndex-1)
		}
	case "down", "j":
		if m.focus == 1 {
			m.scrollPreview(1)
		} else {
			m.notificationIndex = min(m.notificationIndex+1, last)
		}
	case "enter":
		if m.notificationIndex < len(values) {
			return m, openURL(values[m.notificationIndex].URL)
		}
	}
	return m, nil
}

func (m Model) updateNotificationSearch(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.notificationFilter = ""
		m.notificationIndex = 0
		m.mode = modeNotifications
	case "enter", "down":
		m.mode = modeNotifications
	case "backspace":
		value := []rune(m.notificationFilter)
		if len(value) > 0 {
			m.notificationFilter = string(value[:len(value)-1])
			m.notificationIndex = 0
		}
	default:
		if key.Key().Text != "" {
			m.notificationFilter += key.Key().Text
			m.notificationIndex = 0
		}
	}
	return m, nil
}

func (m Model) updateRepoSearch(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.repoFilter = ""
		m.repoSelected = 0
		m.mode = modeRepos
	case "enter", "down":
		m.mode = modeRepos
	case "backspace":
		value := []rune(m.repoFilter)
		if len(value) > 0 {
			m.repoFilter = string(value[:len(value)-1])
			m.repoSelected = 0
		}
	default:
		if key.Key().Text != "" {
			m.repoFilter += key.Key().Text
			m.repoSelected = 0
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
		if tab := domain.Tab(int(key.String()[0] - '1')); m.tabHasEntries(tab) {
			m.tab = tab
			m.focus = 0
		}
	case "left", "h":
		if m.focus == 1 {
			m.selectPreviewSection(m.previewSection - 1)
		} else {
			m.stepTab(-1)
		}
	case "right", "l":
		if m.focus == 1 {
			m.selectPreviewSection(m.previewSection + 1)
		} else {
			m.stepTab(1)
		}
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup":
		m.moveGroup(-1)
	case "pgdown":
		m.moveGroup(1)
	case "tab", "ctrl+n":
		m.cycleFocus(1)
	case "shift+tab":
		m.cycleFocus(-1)
	case "/":
		m.mode = modeSearch
	case "r":
		command := m.beginRefresh()
		m.snackbarGeneration++
		m.snackbar, m.snackbarError = "Refreshing…", false
		return m, tea.Batch(command, expireSnackbar(m.snackbarGeneration))
	case "b":
		m.groupByRepository = !m.groupByRepository
	case "p":
		m.previewVisible = !m.previewVisible
		if !m.previewVisible && m.focus == 1 {
			m.focus = 0
		}
	case "s":
		m.scopes[m.tab] = (m.scopes[m.tab] + 1) % scopeCount
		m.selected[m.tab] = 0
		if m.store.Account.Login == "" {
			return m, nil
		}
		if m.scopes[m.tab] == scopeDismissed {
			ids := m.dismissedIDs(m.tab)
			if len(ids) == 0 {
				m.scopeLoading[m.tab] = false
				m.status = "No dismissed pull requests"
				return m, nil
			}
			m.scopeLoading[m.tab] = true
			m.status = "Loading Dismissed…"
			return m, loadDismissed(m.client, m.tab, ids)
		}
		m.status = fmt.Sprintf("Loading %s…", m.scopes[m.tab].name())
		m.scopeLoading[m.tab] = true
		return m, loadScope(m.client, m.store.Account.Login, m.tab, m.historyWindow(), m.queryState(m.tab))
	case "?":
		m.mode = modeSettings
		m.settings = ui.NewSettings(m.config, m.width, m.height)
		return m, m.requestOrganizations()
	case "a":
		if pr, ok := m.selectedPR(); ok {
			m.store.TogglePR(pr.Key)
		}
		return m, m.persist()
	case "d":
		pr, ok := m.selectedPR()
		if !ok {
			return m, nil
		}
		verb := "Dismissed"
		if m.store.DismissedIn[m.tab][pr.Key] {
			m.store.Undismiss(m.tab, pr.Key)
			verb = "Restored"
		} else {
			m.store.Dismiss(m.tab, pr.Key)
		}
		m.snackbarGeneration++
		m.snackbar, m.snackbarError = fmt.Sprintf("%s %s#%d", verb, pr.Repository, pr.Number), false
		return m, tea.Batch(m.persist(), expireSnackbar(m.snackbarGeneration))
	case "y":
		pr, ok := m.selectedPR()
		if !ok {
			return m, nil
		}
		m.snackbarGeneration++
		m.snackbar, m.snackbarError = "Copied "+pr.URL, false
		return m, tea.Batch(tea.SetClipboard(pr.URL), expireSnackbar(m.snackbarGeneration))
	case "z":
		m.mode = modeRepos
		return m, m.requestRepositories()
	case "N":
		if m.focus == 1 && m.previewSection == 2 {
			m.jumpActivity(false)
		}
	case "n":
		if m.focus == 1 && m.previewSection == 2 {
			m.jumpActivity(true)
			return m, nil
		}
		m.mode = modeNotifications
		m.notificationIndex = 0
		m.focus = 0
		m.notificationsLoading = m.client != nil && !m.notificationsLoaded
		return m, m.requestNotifications()
	case "A":
		m.mode = modeConfirmAll
	case "enter":
		pr, ok := m.selectedPR()
		if !ok {
			return m, nil
		}
		if check, found := firstFailingCheck(pr); found && m.focus == 1 && m.previewSection == 1 {
			return m, openURL(check.URL)
		}
		return m, openURL(pr.URL)
	case "esc":
		m.filters[m.tab] = ""
	}
	return m, nil
}

func firstFailingCheck(pr domain.PullRequest) (domain.CheckSnapshot, bool) {
	var first domain.CheckSnapshot
	found := false
	for _, check := range pr.CheckSnapshots {
		if !domain.CheckFailed(check.Conclusion) || check.URL == "" {
			continue
		}
		if !found || check.Name < first.Name {
			first, found = check, true
		}
	}
	return first, found
}

func (m Model) updateMouse(message tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := message.Mouse()
	if m.mode == modeSettings {
		return m.updateSettingsMouse(message)
	}
	if m.mode == modeRepos || m.mode == modeRepoSearch {
		return m.updateRepositoryMouse(message)
	}
	if m.mode == modeNotifications || m.mode == modeNotificationSearch {
		return m.updateNotificationMouse(message)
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
			if m.tabHasEntries(tab) {
				m.tab, m.focus = tab, 0
			}
			return
		}
		position += width + 1
	}
}

func (m *Model) stepTab(direction int) {
	for tab := m.tab + domain.Tab(direction); tab >= 0 && tab < domain.TabCount; tab += domain.Tab(direction) {
		if m.tabHasEntries(tab) {
			m.tab = tab
			return
		}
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
		if mouse.Button != tea.MouseLeft {
			return m, nil
		}
		if mouse.Y == 0 {
			if index := tabIndexAt(settingsTabs, mouse.X); index >= 0 {
				m.settings.Tab = index
			}
			return m, nil
		}
		total := len(m.settingsLines())
		row := mouse.Y - 2 + m.settingsWindow(total)
		if m.settings.Tab != 0 || row < 0 || row >= total {
			return m, nil
		}
		if row == m.settings.Cursor {
			return m.updateSettings(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
		}
		m.settings.Cursor = row
	}
	return m, nil
}

func (m *Model) scrollSettings(delta int) {
	tab := m.settings.Tab
	limit := max(0, len(m.settingsLines())-m.settingsBodyHeight())
	m.settings.Scroll[tab] = min(max(0, m.settings.Scroll[tab]+delta), limit)
}

func (m Model) updateRepositoryMouse(message tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := message.Mouse()
	last := max(0, len(m.filteredRepositories())-1)
	switch message.(type) {
	case tea.MouseWheelMsg:
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.repoSelected = max(0, min(m.repoSelected, last)-1)
		case tea.MouseWheelDown:
			m.repoSelected = min(m.repoSelected+1, last)
		}
	case tea.MouseClickMsg:
		if mouse.Button == tea.MouseLeft {
			m.selectRepositoryAt(mouse.X, mouse.Y)
		}
	}
	return m, nil
}

func (m *Model) selectRepositoryAt(x, y int) {
	leftWidth, _, _, bodyHeight := m.paneSizes()
	values := m.filteredRepositories()
	if x >= leftWidth || !m.reposLoaded || len(values) == 0 {
		return
	}
	searchHeight := lipgloss.Height(m.searchBox(leftWidth, "", "", false, "", "⌕ "))
	listTop := lipgloss.Height(m.tabsView()) - 1 + searchHeight + 1
	height := max(1, bodyHeight-searchHeight-1)
	rows := repositoryRows(values)
	line := y - listTop
	position := repositoryWindow(rows, min(max(0, m.repoSelected), len(values)-1), height) + line
	if line < 0 || line >= height || position >= len(rows) || rows[position].header {
		return
	}
	m.repoSelected = rows[position].index
}

func (m Model) updateNotificationMouse(message tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := message.Mouse()
	switch message.(type) {
	case tea.MouseWheelMsg:
		switch mouse.Button {
		case tea.MouseWheelUp:
			return m.updateNotifications(tea.KeyPressMsg(tea.Key{Code: tea.KeyUp}))
		case tea.MouseWheelDown:
			return m.updateNotifications(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
		}
	case tea.MouseClickMsg:
		if mouse.Button == tea.MouseLeft {
			m.selectNotificationAt(mouse.X, mouse.Y)
		}
	}
	return m, nil
}

func (m *Model) selectNotificationAt(x, y int) {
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
	values := m.filteredNotifications()
	if !m.notificationsLoaded || len(values) == 0 {
		return
	}
	searchHeight := lipgloss.Height(m.searchBox(leftWidth, "", "", false, "", "⌕ "))
	height := max(1, bodyHeight-searchHeight-1)
	line := y - (bodyTop + searchHeight + 1)
	if line < 0 || line >= height {
		return
	}
	for _, index := range listWindow(make([]listRow, len(values)), min(m.notificationIndex, len(values)-1), height) {
		if line < prRowHeight {
			m.notificationIndex, m.focus = index, 0
			return
		}
		line -= prRowHeight
	}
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
	filterHeight := lipgloss.Height(m.filterView(leftWidth))
	listTop := bodyTop + filterHeight + 2
	rows := m.listRows(m.tab)
	if y < listTop || len(rows) == 0 {
		return
	}
	height := max(1, bodyHeight-filterHeight-2)
	visibleRows := listWindow(rows, m.selectedListRow(rows), height)
	line := y - listTop
	for _, index := range visibleRows {
		rowHeight := listRowHeight(rows[index])
		if line < rowHeight {
			if rows[index].header {
				return
			}
			for selected, key := range m.filtered(m.tab) {
				if key == rows[index].key {
					m.selected[m.tab], m.focus = selected, 0
					return
				}
			}
			return
		}
		line -= rowHeight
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

func (m *Model) jumpActivity(forward bool) {
	pr, ok := m.selectedPR()
	if !ok {
		return
	}
	width, _ := m.previewSize()
	_, starts := m.activityLayout(pr, width)
	scroll := m.currentPreviewScroll(pr.Key)
	for index := range starts {
		start := starts[index]
		if !forward {
			start = starts[len(starts)-1-index]
		}
		if (forward && start > scroll) || (!forward && start < scroll) {
			m.scrollPreview(start - scroll)
			return
		}
	}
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
	keys := m.orderedKeys(m.tab)
	if len(keys) == 0 {
		m.selected[m.tab] = 0
		return
	}
	target := keys[0]
	if bottom {
		target = keys[len(keys)-1]
	}
	m.selectKey(target)
}

func (m *Model) move(delta int) {
	if m.focus == 1 {
		m.scrollPreview(delta)
		return
	}
	keys := m.orderedKeys(m.tab)
	if len(keys) == 0 {
		m.selected[m.tab] = 0
		return
	}
	selected, ok := m.selectedPR()
	index := 0
	if ok {
		for candidate, key := range keys {
			if key == selected.Key {
				index = candidate
				break
			}
		}
	}
	index = min(max(0, index+delta), len(keys)-1)
	m.selectKey(keys[index])
}

func (m *Model) moveGroup(delta int) {
	if !m.groupByRepository || m.focus == 1 {
		return
	}
	rows := m.listRows(m.tab)
	starts := make([]int, 0)
	for index, row := range rows {
		if row.header {
			starts = append(starts, index+1)
		}
	}
	if len(starts) == 0 {
		return
	}
	selected := m.selectedListRow(rows)
	current := 0
	for group, start := range starts {
		if start <= selected {
			current = group
		}
	}
	target := min(max(0, current+delta), len(starts)-1)
	m.selectKey(rows[starts[target]].key)
}

func (m *Model) cycleFocus(delta int) {
	focuses := []int{0}
	if m.previewVisible {
		focuses = append(focuses, 1)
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

func (m Model) persist() tea.Cmd {
	if m.noCache || m.cachePath == "" {
		return nil
	}
	return saveCache(m.cachePath, m.store)
}

func ignorableCacheError(err error) bool {
	return errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "cache account mismatch")
}
