// Package store tests normalized membership and deterministic activity behavior.
// FEATURE: Activity Feed
package store

import (
	"testing"
	"time"

	"github.com/gennaro-tedesco/gh-glance/internal/domain"
	ghapi "github.com/gennaro-tedesco/gh-glance/internal/github"
)

func TestBaselineDoesNotFloodAndOverlapSharesEntity(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	discovery := ghapi.Discovery{FinishedAt: now}
	discovery.ByTab[domain.TabMine] = []domain.PullRequest{pr}
	discovery.ByTab[domain.TabMentions] = []domain.PullRequest{pr}
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery, now)
	if len(state.Activities) != 0 {
		t.Fatalf("first baseline created %d activities", len(state.Activities))
	}
	if len(state.Entities) != 1 {
		t.Fatalf("got %d normalized entities", len(state.Entities))
	}
}

func TestNewPullRequestsDoNotCreateActivity(t *testing.T) {
	now := time.Now()
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(ghapi.Discovery{FinishedAt: now}, now)

	pr := samplePR(now.Add(time.Minute))
	state.Apply(discovery(pr, pr.UpdatedAt), pr.UpdatedAt)

	if len(state.Activities) != 0 {
		t.Fatalf("new pull request created activity: %#v", state.Activities)
	}
}

func TestDiffDetectsCountChangeAndRepeatedTransitions(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery(pr, now), now)

	pr.ConversationComments++
	pr.State = domain.StateClosed
	pr.UpdatedAt = now.Add(time.Minute)
	state.Apply(discovery(pr, pr.UpdatedAt), pr.UpdatedAt)
	firstIDs := map[string]bool{}
	for _, event := range state.Activities {
		firstIDs[event.ID] = true
	}
	if len(state.Activities) != 2 {
		t.Fatalf("got %d events, want comment and lifecycle", len(state.Activities))
	}

	pr.State = domain.StateOpen
	pr.UpdatedAt = now.Add(2 * time.Minute)
	state.Apply(discovery(pr, pr.UpdatedAt), pr.UpdatedAt)
	pr.State = domain.StateClosed
	pr.UpdatedAt = now.Add(3 * time.Minute)
	state.Apply(discovery(pr, pr.UpdatedAt), pr.UpdatedAt)
	if len(state.Activities) != 4 {
		t.Fatalf("got %d events after repeated transition", len(state.Activities))
	}
	for _, event := range state.Activities[:2] {
		if firstIDs[event.ID] {
			t.Fatal("repeated transition collapsed to an old ID")
		}
	}
}

func TestReviewRequestDisappearanceRemovesPR(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	first := discovery(pr, now)
	first.ByTab[domain.TabMine] = nil
	first.ByTab[domain.TabReview] = []domain.PullRequest{pr}
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(first, now)

	next := ghapi.Discovery{FinishedAt: now.Add(time.Minute)}
	state.Apply(next, next.FinishedAt)
	if len(state.Tabs[domain.TabReview]) != 0 {
		t.Fatal("review request that is no longer current is still listed")
	}
	found := false
	for _, event := range state.Activities {
		if event.Summary == "Review request no longer current" {
			found = true
		}
	}
	if !found {
		t.Fatal("removal was not recorded in the activity feed")
	}
}

func TestAcknowledgeUpdatesEveryTab(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery(pr, now), now)
	pr.ConversationComments++
	state.Apply(discovery(pr, now.Add(time.Minute)), now.Add(time.Minute))
	if state.UnreadPRs(domain.TabMine) != 1 || state.UnreadPRs(domain.TabMentions) != 1 {
		t.Fatal("expected unread PR in overlapping tabs")
	}
	state.AcknowledgePR(pr.Key)
	if state.UnreadEvents() != 0 {
		t.Fatal("acknowledgement did not clear shared events")
	}
}

func TestTogglePRMarksAllReadThenLatestUnread(t *testing.T) {
	now := time.Now()
	key := samplePR(now).Key
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Activities = []domain.Activity{
		{ID: "latest", PR: key, Kind: domain.ActivityComment, DetectedAt: now},
		{ID: "older", PR: key, Kind: domain.ActivityReview, DetectedAt: now.Add(-time.Minute)},
		{ID: "discovery", PR: key, Kind: domain.ActivityNewPR, DetectedAt: now.Add(time.Minute)},
	}

	state.TogglePR(key)
	if state.UnreadEvents() != 0 {
		t.Fatal("toggle did not mark PR activity read")
	}
	state.TogglePR(key)
	if state.Activities[0].Read || !state.Activities[1].Read || !state.Activities[2].Read {
		t.Fatalf("toggle did not restore only latest eligible activity: %#v", state.Activities)
	}
}

func TestClosedBySurvivesRefreshUntilStateChanges(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	pr.State = domain.StateMerged
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery(pr, now), now)
	merged := state.Entities[pr.Key]
	merged.ClosedBy = "merger"
	state.Entities[pr.Key] = merged

	state.Apply(discovery(pr, now.Add(time.Minute)), now.Add(time.Minute))
	if got := state.Entities[pr.Key].ClosedBy; got != "merger" {
		t.Fatalf("ClosedBy lost on refresh: %q", got)
	}
	pr.State = domain.StateOpen
	state.Apply(discovery(pr, now.Add(2*time.Minute)), now.Add(2*time.Minute))
	if got := state.Entities[pr.Key].ClosedBy; got != "" {
		t.Fatalf("ClosedBy kept after reopen: %q", got)
	}
}

func TestSwitchingStateScopeDoesNotCreateMembershipActivity(t *testing.T) {
	now := time.Now()
	open := samplePR(now)
	open.ReviewDecision = ""
	closed := samplePR(now)
	closed.Key.NodeID, closed.Number, closed.State = "PR_closed", 7, domain.StateClosed

	state := New(domain.Account{Host: "github.com", Login: "me"})
	openOnly := ghapi.Discovery{FinishedAt: now}
	openOnly.ByTab[domain.TabReview] = []domain.PullRequest{open}
	state.Apply(openOnly, now)

	all := ghapi.Discovery{FinishedAt: now.Add(time.Minute)}
	all.ByTab[domain.TabReview] = []domain.PullRequest{open, closed}
	all.ByTab[domain.TabMentions] = []domain.PullRequest{closed}
	state.Apply(all, now.Add(time.Minute))

	back := ghapi.Discovery{FinishedAt: now.Add(2 * time.Minute)}
	back.ByTab[domain.TabReview] = []domain.PullRequest{open}
	state.Apply(back, now.Add(2*time.Minute))

	if len(state.Activities) != 0 {
		t.Fatalf("switching between open and all states created activity: %#v", state.Activities)
	}
}

func discovery(pr domain.PullRequest, at time.Time) ghapi.Discovery {
	value := ghapi.Discovery{FinishedAt: at}
	value.ByTab[domain.TabMine] = []domain.PullRequest{pr}
	value.ByTab[domain.TabMentions] = []domain.PullRequest{pr}
	return value
}

func samplePR(now time.Time) domain.PullRequest {
	return domain.PullRequest{
		Key: domain.PRKey{Host: "github.com", NodeID: "PR_1"}, Repository: "acme/api",
		Number: 42, Title: "Improve auth", URL: "https://github.com/acme/api/pull/42",
		HeadBranch: "feature/auth", BaseBranch: "main", HeadOID: "abc", State: domain.StateOpen,
		CreatedAt: now, UpdatedAt: now,
	}
}
