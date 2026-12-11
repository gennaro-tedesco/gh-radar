// Package app converts network, disk, browser, and timer work into messages.
// FEATURE: Application Runtime
package app

import (
	"context"
	"io"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cli/go-gh/v2/pkg/browser"
	"github.com/gennaro-tedesco/gh-radar/internal/config"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
	ghapi "github.com/gennaro-tedesco/gh-radar/internal/github"
	"github.com/gennaro-tedesco/gh-radar/internal/store"
)

func loadIdentity(client *ghapi.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		account, err := client.Identity(ctx)
		return identityLoadedMsg{account: account, err: err}
	}
}

func loadOrganizations(client *ghapi.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		values, err := client.Organizations(ctx)
		return organizationsLoadedMsg{values: values, err: err}
	}
}

func loadRepositories(client *ghapi.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		values, err := client.Repositories(ctx)
		return repositoriesLoadedMsg{values: values, err: err}
	}
}

func loadReadme(client *ghapi.Client, repository string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		body, err := client.Readme(ctx, repository)
		return readmeLoadedMsg{repository: repository, body: body, err: err}
	}
}

func loadNotifications(client *ghapi.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		values, bodies, err := client.Notifications(ctx)
		return notificationsLoadedMsg{values: values, bodies: bodies, err: err}
	}
}

func refreshTab(client *ghapi.Client, login string, tab domain.Tab, historyWindow time.Duration, state string, generation uint64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		result, err := client.DiscoverTab(ctx, login, tab, historyWindow, state)
		return refreshTabResultMsg{generation: generation, tab: tab, state: state, result: result, err: err}
	}
}

func loadScope(client *ghapi.Client, login string, tab domain.Tab, historyWindow time.Duration, state string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		result, err := client.DiscoverTab(ctx, login, tab, historyWindow, state)
		return scopeLoadedMsg{tab: tab, state: state, result: result, err: err}
	}
}

func loadDismissed(client *ghapi.Client, tab domain.Tab, nodeIDs []string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var items []domain.PullRequest
		for start := 0; start < len(nodeIDs); start += ghapi.DetailBatchSize {
			batch, _, err := client.Hydrate(ctx, nodeIDs[start:min(start+ghapi.DetailBatchSize, len(nodeIDs))])
			if err != nil {
				return dismissedLoadedMsg{tab: tab, err: err}
			}
			items = append(items, batch...)
		}
		return dismissedLoadedMsg{tab: tab, items: items}
	}
}

func hydrate(client *ghapi.Client, nodeIDs []string, generation uint64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		items, bodies, err := client.Hydrate(ctx, nodeIDs)
		return detailLoadedMsg{generation: generation, items: items, bodies: bodies, err: err}
	}
}

func loadClosedBy(client *ghapi.Client, key domain.PRKey) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		login, err := client.ClosedBy(ctx, key.NodeID)
		return closedByLoadedMsg{key: key, login: login, err: err}
	}
}

func loadCache(path string, account domain.Account) tea.Cmd {
	return func() tea.Msg {
		value, err := store.LoadCache(path, account)
		return cacheLoadedMsg{state: value, err: err}
	}
}

func saveCache(path string, state store.State) tea.Cmd {
	return func() tea.Msg {
		return cacheSavedMsg{err: store.SaveCache(path, state)}
	}
}

func saveConfiguration(path string, value config.Config) tea.Cmd {
	return func() tea.Msg {
		err := config.Save(path, value)
		return configSavedMsg{value: value, err: err}
	}
}

func openURL(url string) tea.Cmd {
	return func() tea.Msg {
		opener := browser.New("", io.Discard, io.Discard)
		return browserOpenedMsg{err: opener.Browse(url)}
	}
}

func (m *Model) showError(text string, err error) tea.Cmd {
	m.snackbarGeneration++
	m.snackbar, m.snackbarError = text+": "+err.Error(), true
	return expireSnackbar(m.snackbarGeneration)
}

func expireSnackbar(generation uint64) tea.Cmd {
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg {
		return snackbarExpiredMsg{generation: generation}
	})
}

func schedule(interval time.Duration, generation uint64) tea.Cmd {
	return tea.Tick(interval, func(at time.Time) tea.Msg {
		return tickMsg{generation: generation, at: at}
	})
}

func loadDescriptions(client *ghapi.Client, keys []domain.PRKey) tea.Cmd {
	nodeIDs := make([]string, len(keys))
	for index, key := range keys {
		nodeIDs[index] = key.NodeID
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		bodies, err := client.Descriptions(ctx, nodeIDs)
		return descriptionsLoadedMsg{keys: keys, bodies: bodies, err: err}
	}
}
