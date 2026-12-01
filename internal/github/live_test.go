// Package github contains an opt-in authenticated schema integration check.
// FEATURE: GitHub Retrieval
package github

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLiveSchema(t *testing.T) {
	if os.Getenv("GH_GLANCE_LIVE") != "1" {
		t.Skip("set GH_GLANCE_LIVE=1 to run authenticated schema verification")
	}
	client, err := NewClient("github.com")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	account, err := client.Identity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.searchPage(ctx, "is:pr author:"+account.Login+" sort:updated-desc", nil)
	if err != nil {
		t.Fatal(err)
	}
	if page.Search.IssueCount > 0 && len(page.Search.Nodes) == 0 {
		t.Fatal("search returned a count without nodes")
	}
	if page.RateLimit.Cost <= 0 {
		t.Fatalf("invalid rate cost %d", page.RateLimit.Cost)
	}
	t.Logf("viewer=%s nodes=%d cost=%d remaining=%d", account.Login, len(page.Search.Nodes), page.RateLimit.Cost, page.RateLimit.Remaining)
	started := time.Now()
	discovery, err := client.Discover(ctx, account.Login, 30*24*time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 20*time.Second {
		t.Fatalf("initial discovery took %s, want at most 20s", elapsed)
	}
	t.Logf(
		"discovery mine=%d review=%d mentions=%d duration=%s",
		len(discovery.ByTab[0]),
		len(discovery.ByTab[1]),
		len(discovery.ByTab[2]),
		time.Since(started),
	)
}
