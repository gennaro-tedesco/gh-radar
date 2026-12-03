// Package app defines the Bubble Tea root model and typed messages.
// FEATURE: Application Runtime
package app

import (
	"time"

	"github.com/gennaro-tedesco/gh-radar/internal/config"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
	ghapi "github.com/gennaro-tedesco/gh-radar/internal/github"
	"github.com/gennaro-tedesco/gh-radar/internal/store"
)

type identityLoadedMsg struct {
	account domain.Account
	err     error
}

type organizationsLoadedMsg struct {
	values []domain.Organization
	err    error
}

type repositoriesLoadedMsg struct {
	values []domain.Repository
	err    error
}

type readmeLoadedMsg struct {
	repository string
	body       string
	err        error
}

type notificationsLoadedMsg struct {
	values []domain.Notification
	bodies map[string]string
	err    error
}

type refreshTabResultMsg struct {
	generation uint64
	tab        domain.Tab
	state      string
	result     ghapi.TabDiscovery
	err        error
}

type scopeLoadedMsg struct {
	tab    domain.Tab
	state  string
	result ghapi.TabDiscovery
	err    error
}

type dismissedLoadedMsg struct {
	tab   domain.Tab
	items []domain.PullRequest
	err   error
}

type detailLoadedMsg struct {
	generation uint64
	items      []domain.PullRequest
	bodies     map[string]string
	err        error
}

type closedByLoadedMsg struct {
	key   domain.PRKey
	login string
	err   error
}

type cacheLoadedMsg struct {
	state store.State
	err   error
}

type cacheSavedMsg struct{ err error }

type configSavedMsg struct {
	value config.Config
	err   error
}

type browserOpenedMsg struct{ err error }

type snackbarExpiredMsg struct{ generation uint64 }

type tickMsg struct {
	generation uint64
	at         time.Time
}

type descriptionsLoadedMsg struct {
	keys   []domain.PRKey
	bodies map[string]string
	err    error
}
