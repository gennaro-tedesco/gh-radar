// Package store tests private, account-namespaced cache persistence.
// FEATURE: Local Persistence
package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gennaro-tedesco/gh-radar/internal/domain"
)

func TestCacheRoundTripAndAccountIsolation(t *testing.T) {
	account := domain.Account{Host: "github.com", Login: "me"}
	state := New(account)
	key := domain.PRKey{Host: "github.com", NodeID: "PR_1"}
	state.Entities[key] = domain.PullRequest{Key: key, Repository: "acme/api", Number: 1}
	state.SetDescriptions(map[domain.PRKey]string{key: "## Summary"})
	state.Tabs[domain.TabMine] = []domain.PRKey{key}
	state.Repositories = []domain.Repository{{FullName: "acme/api", Owner: "acme", URL: "https://github.com/acme/api"}}
	path := filepath.Join(t.TempDir(), "cache", "state.json")
	if err := SaveCache(path, state); err != nil {
		t.Fatal(err)
	}
	got, err := LoadCache(path, account)
	if err != nil {
		t.Fatal(err)
	}
	if got.Account != account {
		t.Fatalf("got %#v", got.Account)
	}
	if got.Entities[key].Repository != "acme/api" {
		t.Fatal("normalized entity did not survive cache round trip")
	}
	if got.Descriptions[key] != "## Summary" {
		t.Fatal("description did not survive cache round trip")
	}
	if len(got.Repositories) != 1 || got.Repositories[0] != state.Repositories[0] {
		t.Fatalf("repositories did not survive cache round trip: %v", got.Repositories)
	}
	if _, err := LoadCache(path, domain.Account{Host: "github.com", Login: "other"}); err == nil {
		t.Fatal("expected account mismatch")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("cache permissions are too broad: %o", info.Mode().Perm())
	}
}

func TestCorruptCacheFailsSafely(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(path, domain.Account{}); err == nil {
		t.Fatal("expected corrupt cache error")
	}
}
