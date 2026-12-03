// Package app contains an opt-in authenticated retrieval-to-render integration check.
// FEATURE: Application Runtime
package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gennaro-tedesco/gh-radar/internal/config"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
	ghapi "github.com/gennaro-tedesco/gh-radar/internal/github"
	"github.com/gennaro-tedesco/gh-radar/internal/store"
)

func TestLiveCurrentTabReachesRenderedDashboard(t *testing.T) {
	if os.Getenv("GH_RADAR_LIVE") != "1" {
		t.Skip("set GH_RADAR_LIVE=1 to run authenticated UI integration")
	}
	client, err := ghapi.NewClient("github.com")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	account, err := client.Identity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found, err := client.DiscoverTab(ctx, account.Login, domain.TabMine, 7*24*time.Hour, "is:open")
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Items) == 0 {
		t.Fatal("GitHub returned no authored pull requests")
	}
	detailCount := min(10, len(found.Items))
	ids := make([]string, detailCount)
	for index := range ids {
		ids[index] = found.Items[index].Key.NodeID
	}
	details, _, err := client.Hydrate(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(details) == 0 {
		t.Fatal("detail hydration returned no pull requests")
	}
	model := Model{
		client:       client,
		config:       config.Default(),
		store:        store.New(account),
		tab:          domain.TabMine,
		width:        160,
		height:       40,
		refreshing:   true,
		generation:   1,
		refreshOrder: []domain.Tab{domain.TabMine},
	}
	model.config.HistoryWindow = "192h"
	updated, _ := model.Update(refreshTabResultMsg{
		generation: 1,
		tab:        domain.TabMine,
		state:      "is:open",
		result:     found,
	})
	rendered := updated.(Model)
	rendered.store.MergeDetails(details, time.Now())
	if len(rendered.filtered(domain.TabMine)) != len(found.Items) {
		t.Fatalf("window view has %d rows for %d API items updated in window", len(rendered.filtered(domain.TabMine)), len(found.Items))
	}
	if expected := fmt.Sprintf("My Pull Requests (%d)", len(found.Items)); !strings.Contains(rendered.tabsView(), expected) {
		t.Fatalf("tab bar does not contain %q", expected)
	}
	first := found.Items[0]
	if !strings.Contains(rendered.View().Content, first.Repository) {
		t.Fatalf("rendered dashboard does not contain %s", first.Repository)
	}
	t.Logf("rendered %d authored pull requests updated in 7 days; first=%s #%d", len(found.Items), first.Repository, first.Number)
}
