// Package app owns all mutable runtime state in the Bubble Tea update loop.
// FEATURE: Application Runtime
package app

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/gennaro-tedesco/gh-radar/internal/config"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
	ghapi "github.com/gennaro-tedesco/gh-radar/internal/github"
	"github.com/gennaro-tedesco/gh-radar/internal/store"
	"github.com/gennaro-tedesco/gh-radar/internal/ui"
)

type mode int

const (
	modeNormal mode = iota
	modeSearch
	modeSettings
	modeConfirmAll
	modeRepos
	modeRepoSearch
	modeNotifications
	modeNotificationSearch
)

type Model struct {
	client                *ghapi.Client
	config                config.Config
	configPath            string
	cachePath             string
	noCache               bool
	store                 store.State
	organizations         []domain.Organization
	orgsRequested         bool
	reposRequested        bool
	reposLoaded           bool
	reposErr              error
	repoFilter            string
	repoSelected          int
	notificationIndex     int
	notificationFilter    string
	notifications         []domain.Notification
	notificationsLoaded   bool
	notificationsLoading  bool
	notificationsFetching bool
	notificationsErr      error
	readmes               map[string]string
	tab                   domain.Tab
	selected              [domain.TabCount]int
	filters               [domain.TabCount]string
	groupByRepository     bool
	excludes              []*regexp.Regexp
	pendingG              bool
	hydrated              map[domain.PRKey]hydrationMark
	closedByRequested     map[domain.PRKey]bool
	descriptionRequests   map[domain.PRKey]descriptionState
	previewSection        int
	previewScroll         int
	previewScrollKey      domain.PRKey
	previewVisible        bool
	scopes                [domain.TabCount]scope
	scopeLoading          [domain.TabCount]bool
	focus                 int
	mode                  mode
	settings              *ui.Settings
	width                 int
	height                int
	refreshing            bool
	refreshQueued         bool
	generation            uint64
	refreshOrder          []domain.Tab
	refreshIndex          int
	refreshBaseline       bool
	refreshAnySuccess     bool
	refreshHadError       bool
	hydrationQueue        [][]string
	hydrationIndex        int
	cacheDirty            bool
	visible               *[domain.TabCount][]domain.PRKey
	markdown              *markdownCache
	timerGeneration       uint64
	status                string
	snackbar              string
	snackbarGeneration    uint64
	snackbarError         bool
	lastError             error
	spinner               spinner.Model
	spinning              bool
}

func New(client *ghapi.Client, value config.Config, configPath string, noCache bool) Model {
	excludes, _ := config.CompileExclude(value.ExcludePattern)
	return Model{
		client: client, config: value, configPath: configPath, noCache: noCache, excludes: excludes,
		previewVisible: value.ShowPreview, groupByRepository: value.GroupByRepository,
		width: 100, height: 30, status: "Loading identity…", markdown: &markdownCache{},
		spinner: spinner.New(spinner.WithSpinner(spinner.Line), spinner.WithStyle(lipgloss.NewStyle().Foreground(themeColor(palettes[value.Theme].Accent)))),
	}
}

func (m Model) Init() tea.Cmd {
	return loadIdentity(m.client)
}

func (m Model) withVisibleKeys() Model {
	var visible [domain.TabCount][]domain.PRKey
	for tab := domain.Tab(0); tab < domain.TabCount; tab++ {
		visible[tab] = m.filtered(tab)
	}
	m.visible = &visible
	return m
}

func (m Model) tabHasEntries(tab domain.Tab) bool {
	m.visible = nil
	m.filters[tab] = ""
	return len(m.filtered(tab)) > 0
}

type scope int

const (
	scopeOpen scope = iota
	scopeClosed
	scopeDismissed
	scopeCount
)

func (s scope) name() string {
	switch s {
	case scopeClosed:
		return "Closed"
	case scopeDismissed:
		return "Dismissed"
	}
	return "Open"
}

func (m Model) queryState(tab domain.Tab) string {
	if m.scopes[tab] == scopeClosed {
		return "is:closed"
	}
	return "is:open"
}

func (m Model) dismissedIDs(tab domain.Tab) []string {
	ids := make([]string, 0, len(m.store.DismissedIn[tab]))
	for key := range m.store.DismissedIn[tab] {
		ids = append(ids, key.NodeID)
	}
	return ids
}

func (m Model) excluded(repository string) bool {
	for _, expression := range m.excludes {
		if expression.MatchString(repository) {
			return true
		}
	}
	return false
}

func (m Model) scopedKeys(tab domain.Tab) []domain.PRKey {
	if m.scopes[tab] == scopeDismissed {
		keys := make([]domain.PRKey, 0, len(m.store.DismissedIn[tab]))
		for key := range m.store.DismissedIn[tab] {
			if pr, ok := m.store.Entities[key]; ok && !m.excluded(pr.Repository) {
				keys = append(keys, key)
			}
		}
		slices.SortFunc(keys, func(a, b domain.PRKey) int {
			return m.store.Entities[b].UpdatedAt.Compare(m.store.Entities[a].UpdatedAt)
		})
		return keys
	}
	keys := make([]domain.PRKey, 0, len(m.store.Tabs[tab]))
	cutoff := time.Now().Add(-m.historyWindow())
	for _, key := range m.store.Tabs[tab] {
		pr := m.store.Entities[key]
		if m.store.DismissedIn[tab][key] || pr.UpdatedAt.Before(cutoff) || m.excluded(pr.Repository) {
			continue
		}
		if (m.scopes[tab] == scopeOpen) == (pr.State == domain.StateOpen) {
			keys = append(keys, key)
		}
	}
	return keys
}

func (m Model) filtered(tab domain.Tab) []domain.PRKey {
	if m.visible != nil {
		return m.visible[tab]
	}
	keys := m.scopedKeys(tab)
	term := strings.TrimSpace(m.filters[tab])
	if term == "" {
		return append([]domain.PRKey(nil), keys...)
	}
	matched := make([]domain.PRKey, 0, len(keys))
	for _, key := range keys {
		if matchesTerms(m.store.Entities[key].FilterValue(), term) {
			matched = append(matched, key)
		}
	}
	result := make([]domain.PRKey, 0, len(matched))
	numeric := strings.TrimPrefix(term, "#")
	exact, err := strconv.Atoi(numeric)
	if err == nil {
		for _, key := range matched {
			if m.store.Entities[key].Number == exact {
				result = append(result, key)
			}
		}
	}
	for _, key := range matched {
		if err == nil && m.store.Entities[key].Number == exact {
			continue
		}
		result = append(result, key)
	}
	return result
}

func matchesTerms(value, query string) bool {
	value = strings.ToLower(value)
	for _, term := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(value, term) {
			return false
		}
	}
	return true
}

type listRow struct {
	key        domain.PRKey
	repository string
	header     bool
	grouped    bool
	last       bool
}

func (m Model) listRows(tab domain.Tab) []listRow {
	keys := m.filtered(tab)
	if !m.groupByRepository {
		rows := make([]listRow, 0, len(keys))
		for _, key := range keys {
			rows = append(rows, listRow{key: key})
		}
		return rows
	}
	repositories := make([]string, 0)
	grouped := make(map[string][]domain.PRKey)
	for _, key := range keys {
		repository := m.store.Entities[key].Repository
		if _, exists := grouped[repository]; !exists {
			repositories = append(repositories, repository)
		}
		grouped[repository] = append(grouped[repository], key)
	}
	rows := make([]listRow, 0, len(keys)+len(repositories))
	for _, repository := range repositories {
		rows = append(rows, listRow{repository: repository, header: true})
		for index, key := range grouped[repository] {
			rows = append(rows, listRow{key: key, grouped: true, last: index == len(grouped[repository])-1})
		}
	}
	return rows
}

func (m Model) selectedListRow(rows []listRow) int {
	keys := m.filtered(m.tab)
	if len(keys) == 0 {
		return 0
	}
	selected := keys[min(max(0, m.selected[m.tab]), len(keys)-1)]
	for index, row := range rows {
		if !row.header && row.key == selected {
			return index
		}
	}
	return 0
}

func (m Model) orderedKeys(tab domain.Tab) []domain.PRKey {
	rows := m.listRows(tab)
	keys := make([]domain.PRKey, 0, len(rows))
	for _, row := range rows {
		if !row.header {
			keys = append(keys, row.key)
		}
	}
	return keys
}

func (m *Model) selectKey(key domain.PRKey) {
	for index, candidate := range m.filtered(m.tab) {
		if candidate == key {
			m.selected[m.tab] = index
			return
		}
	}
}

func (m Model) selectedPR() (domain.PullRequest, bool) {
	if m.mode == modeNotifications || m.mode == modeNotificationSearch {
		values := m.filteredNotifications()
		if len(values) == 0 {
			return domain.PullRequest{}, false
		}
		pr := values[min(m.notificationIndex, len(values)-1)].PR
		return pr, pr.Number != 0
	}
	keys := m.filtered(m.tab)
	if len(keys) == 0 {
		return domain.PullRequest{}, false
	}
	index := min(max(0, m.selected[m.tab]), len(keys)-1)
	value, exists := m.store.Entities[keys[index]]
	return value, exists
}

func (m Model) interval() time.Duration {
	value, err := time.ParseDuration(m.config.RefreshInterval)
	if err != nil {
		return 30 * time.Second
	}
	return value
}

func (m Model) historyWindow() time.Duration {
	value, err := time.ParseDuration(m.config.HistoryWindow)
	if err != nil {
		return 7 * 24 * time.Hour
	}
	return value
}

func (m *Model) beginRefresh() tea.Cmd {
	if m.refreshing || m.store.Account.Login == "" {
		m.refreshQueued = true
		return nil
	}
	for key, state := range m.descriptionRequests {
		if state == descriptionFailed {
			delete(m.descriptionRequests, key)
		}
	}
	m.closedByRequested = nil
	m.refreshing = true
	m.generation++
	m.refreshOrder = []domain.Tab{m.tab}
	for tab := domain.Tab(0); tab < domain.TabCount; tab++ {
		if tab != m.tab {
			m.refreshOrder = append(m.refreshOrder, tab)
		}
	}
	m.refreshIndex = 0
	m.hydrationQueue, m.hydrationIndex = nil, 0
	m.refreshBaseline = m.store.Baseline
	m.refreshAnySuccess = false
	m.refreshHadError = false
	m.status = "Refreshing…"
	return tea.Batch(m.refreshCurrentTab(), m.requestNotifications())
}

func (m *Model) requestNotifications() tea.Cmd {
	if m.client == nil || m.notificationsFetching {
		return nil
	}
	m.notificationsFetching = true
	return loadNotifications(m.client)
}

func (m Model) refreshCurrentTab() tea.Cmd {
	tab := m.refreshOrder[m.refreshIndex]
	return refreshTab(m.client, m.store.Account.Login, tab, m.historyWindow(), m.queryState(tab), m.generation)
}

const maxHydrated = 50

type hydrationMark struct {
	updatedAt time.Time
	headOID   string
}

func (m Model) needsHydration(pr domain.PullRequest) bool {
	mark, ok := m.hydrated[pr.Key]
	if !ok || !mark.updatedAt.Equal(pr.UpdatedAt) || mark.headOID != pr.HeadOID {
		return true
	}
	checks := pr.Checks
	return checks.Available && (!checks.Complete || checks.Pending > 0)
}

func (m *Model) beginHydration() tea.Cmd {
	seen := make(map[string]bool)
	ids := make([]string, 0, maxHydrated)
	for _, tab := range m.refreshOrder {
		for _, key := range m.store.Tabs[tab] {
			pr := m.store.Entities[key]
			if pr.State != domain.StateOpen || seen[key.NodeID] || !m.needsHydration(pr) {
				continue
			}
			ids = append(ids, key.NodeID)
			seen[key.NodeID] = true
			if len(ids) == maxHydrated {
				break
			}
		}
		if len(ids) == maxHydrated {
			break
		}
	}
	m.hydrationQueue = nil
	for len(ids) > 0 {
		size := min(ghapi.DetailBatchSize, len(ids))
		m.hydrationQueue = append(m.hydrationQueue, append([]string(nil), ids[:size]...))
		ids = ids[size:]
	}
	m.hydrationIndex = 0
	if len(m.hydrationQueue) == 0 {
		return nil
	}
	return hydrate(m.client, m.hydrationQueue[0], m.generation)
}

func (m *Model) reconcile(key domain.PRKey) {
	keys := m.filtered(m.tab)
	for index, candidate := range keys {
		if candidate == key {
			m.selected[m.tab] = index
			return
		}
	}
	if len(keys) == 0 {
		m.selected[m.tab] = 0
	} else {
		m.selected[m.tab] = min(m.selected[m.tab], len(keys)-1)
	}
}

func (m *Model) requestOrganizations() tea.Cmd {
	if m.client == nil || m.orgsRequested {
		return nil
	}
	m.orgsRequested = true
	return loadOrganizations(m.client)
}

func (m *Model) requestRepositories() tea.Cmd {
	if m.client == nil || m.reposRequested {
		return nil
	}
	m.reposRequested = true
	m.reposErr = nil
	return loadRepositories(m.client)
}

func (m Model) filteredRepositories() []domain.Repository {
	term := strings.TrimSpace(m.repoFilter)
	result := make([]domain.Repository, 0, len(m.store.Repositories))
	for _, repository := range m.store.Repositories {
		if m.excluded(repository.FullName) {
			continue
		}
		if term == "" || matchesTerms(strings.TrimPrefix(repository.FullName, repository.Owner+"/"), term) {
			result = append(result, repository)
		}
	}
	return result
}

func (m Model) filteredNotifications() []domain.Notification {
	term := strings.TrimSpace(m.notificationFilter)
	result := make([]domain.Notification, 0, len(m.notifications))
	for _, value := range m.notifications {
		if m.excluded(value.Repository) {
			continue
		}
		if term == "" || matchesTerms(value.Repository+" "+value.Title+" #"+strconv.Itoa(value.Number), term) {
			result = append(result, value)
		}
	}
	return result
}

func (m Model) selectedRepository() (domain.Repository, bool) {
	values := m.filteredRepositories()
	if len(values) == 0 {
		return domain.Repository{}, false
	}
	return values[min(max(0, m.repoSelected), len(values)-1)], true
}

func (m *Model) requestSelectedReadme() tea.Cmd {
	if m.client == nil || (m.mode != modeRepos && m.mode != modeRepoSearch) || !m.previewVisible {
		return nil
	}
	repository, ok := m.selectedRepository()
	if !ok {
		return nil
	}
	if _, requested := m.readmes[repository.FullName]; requested {
		return nil
	}
	if m.readmes == nil {
		m.readmes = make(map[string]string)
	}
	m.readmes[repository.FullName] = ""
	return loadReadme(m.client, repository.FullName)
}

type descriptionState int

const (
	descriptionPending descriptionState = iota + 1
	descriptionFailed
)

func (m Model) animating() bool {
	return m.loadingDescriptions() || m.notificationsLoading || m.refreshing || slices.Contains(m.scopeLoading[:], true)
}

func (m Model) loadingDescriptions() bool {
	for _, state := range m.descriptionRequests {
		if state == descriptionPending {
			return true
		}
	}
	return false
}

func (m *Model) requestDescriptions(keys []domain.PRKey) tea.Cmd {
	if m.client == nil {
		return nil
	}
	if m.descriptionRequests == nil {
		m.descriptionRequests = make(map[domain.PRKey]descriptionState)
	}
	pending := make([]domain.PRKey, 0, ghapi.DescriptionBatchSize)
	for _, key := range keys {
		if m.store.Entities[key].State != domain.StateOpen || m.descriptionRequests[key] != 0 {
			continue
		}
		if _, loaded := m.store.Descriptions[key]; loaded {
			continue
		}
		m.descriptionRequests[key] = descriptionPending
		pending = append(pending, key)
		if len(pending) == ghapi.DescriptionBatchSize {
			break
		}
	}
	if len(pending) == 0 {
		return nil
	}
	return loadDescriptions(m.client, pending)
}

func (m *Model) requestSelectedDescription(pr domain.PullRequest, ok bool) tea.Cmd {
	if !m.previewVisible {
		return nil
	}
	if !ok {
		return nil
	}
	return m.requestDescriptions([]domain.PRKey{pr.Key})
}
