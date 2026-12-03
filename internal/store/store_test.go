// Package store tests normalized membership and deterministic activity behavior.
// FEATURE: Activity Feed
package store

import (
	"testing"
	"time"

	"github.com/gennaro-tedesco/gh-radar/internal/domain"
)

type tabItems [domain.TabCount][]domain.PullRequest

func TestBaselineDoesNotFloodAndOverlapSharesEntity(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	state := New(domain.Account{Host: "github.com", Login: "me"})
	applyAll(&state, discovery(pr), now)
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
	applyAll(&state, tabItems{}, now)

	pr := samplePR(now.Add(time.Minute))
	applyAll(&state, discovery(pr), pr.UpdatedAt)

	if len(state.Activities) != 0 {
		t.Fatalf("new pull request created activity: %#v", state.Activities)
	}
}

func TestDiffDetectsCountChangeAndRepeatedTransitions(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	state := New(domain.Account{Host: "github.com", Login: "me"})
	applyAll(&state, discovery(pr), now)

	pr.ConversationComments++
	pr.State = domain.StateClosed
	pr.UpdatedAt = now.Add(time.Minute)
	applyAll(&state, discovery(pr), pr.UpdatedAt)
	firstIDs := map[string]bool{}
	for _, event := range state.Activities {
		firstIDs[event.ID] = true
	}
	if len(state.Activities) != 2 {
		t.Fatalf("got %d events, want comment and lifecycle", len(state.Activities))
	}

	pr.State = domain.StateOpen
	pr.UpdatedAt = now.Add(2 * time.Minute)
	applyAll(&state, discovery(pr), pr.UpdatedAt)
	pr.State = domain.StateClosed
	pr.UpdatedAt = now.Add(3 * time.Minute)
	applyAll(&state, discovery(pr), pr.UpdatedAt)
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
	first := discovery(pr)
	first[domain.TabMine] = nil
	first[domain.TabReview] = []domain.PullRequest{pr}
	state := New(domain.Account{Host: "github.com", Login: "me"})
	applyAll(&state, first, now)

	applyAll(&state, tabItems{}, now.Add(time.Minute))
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
	applyAll(&state, discovery(pr), now)
	pr.ConversationComments++
	applyAll(&state, discovery(pr), now.Add(time.Minute))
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
	applyAll(&state, discovery(pr), now)
	merged := state.Entities[pr.Key]
	merged.ClosedBy = "merger"
	state.Entities[pr.Key] = merged

	applyAll(&state, discovery(pr), now.Add(time.Minute))
	if got := state.Entities[pr.Key].ClosedBy; got != "merger" {
		t.Fatalf("ClosedBy lost on refresh: %q", got)
	}
	pr.State = domain.StateOpen
	applyAll(&state, discovery(pr), now.Add(2*time.Minute))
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
	applyAll(&state, tabItems{domain.TabReview: {open}}, now)
	applyAll(&state, tabItems{domain.TabReview: {open, closed}, domain.TabMentions: {closed}}, now.Add(time.Minute))
	applyAll(&state, tabItems{domain.TabReview: {open}}, now.Add(2*time.Minute))

	if len(state.Activities) != 0 {
		t.Fatalf("switching between open and all states created activity: %#v", state.Activities)
	}
}

func TestPruneDropsPullRequestsListedInNoTab(t *testing.T) {
	now := time.Now()
	listed := samplePR(now)
	gone := samplePR(now)
	gone.Key.NodeID = "PR_gone"
	state := New(domain.Account{Host: "github.com", Login: "me"})
	applyAll(&state, tabItems{domain.TabMine: {listed, gone}}, now)
	state.SetDescriptions(map[domain.PRKey]string{listed.Key: "kept", gone.Key: "dropped"})

	applyAll(&state, tabItems{domain.TabMine: {listed}}, now.Add(time.Minute))
	state.Prune()
	if _, exists := state.Entities[gone.Key]; exists {
		t.Fatal("unlisted pull request kept")
	}
	if _, exists := state.Descriptions[gone.Key]; exists {
		t.Fatal("unlisted description kept")
	}
	if state.Descriptions[listed.Key] != "kept" || len(state.Entities) != 1 {
		t.Fatal("listed pull request pruned")
	}
}

func TestDismissedPRReturnsOnlyWhenExplicitlyMentioned(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	state := New(domain.Account{Host: "github.com", Login: "me"})
	applyAll(&state, discovery(pr), now)
	state.Dismiss(domain.TabMine, pr.Key)

	pr.CommentSnapshots = []domain.CommentSnapshot{{ID: "c1", Actor: "bob", UpdatedAt: now, Body: "thanks @me-too and @mentor"}}
	pr.CommentsComplete = true
	state.MergeDetails([]domain.PullRequest{pr}, now.Add(time.Minute))
	if !state.DismissedIn[domain.TabMine][pr.Key] {
		t.Fatal("comment without an exact mention restored the PR")
	}

	pr.CommentSnapshots = append(pr.CommentSnapshots, domain.CommentSnapshot{ID: "c2", Actor: "bob", UpdatedAt: now, Body: "ping @Me please"})
	state.MergeDetails([]domain.PullRequest{pr}, now.Add(2*time.Minute))
	if state.DismissedIn[domain.TabMine][pr.Key] {
		t.Fatal("comment mentioning the account did not restore the PR")
	}
}

func TestDismissedPRReturnsWhenReviewMentionsAccount(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	pr.ReviewsComplete = true
	state := New(domain.Account{Host: "github.com", Login: "me"})
	applyAll(&state, discovery(pr), now)
	state.Dismiss(domain.TabMine, pr.Key)

	pr.ReviewSnapshots = []domain.ReviewSnapshot{{ID: "r1", Actor: "bob", State: "COMMENTED", SubmittedAt: now, Body: "@me can you look?"}}
	pr.ReviewsComplete = true
	state.MergeDetails([]domain.PullRequest{pr}, now.Add(time.Minute))
	if state.DismissedIn[domain.TabMine][pr.Key] {
		t.Fatal("review mentioning the account did not restore the PR")
	}
}

func TestPruneKeepsDismissedPullRequestsAndTheirEntities(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	state := New(domain.Account{Host: "github.com", Login: "me"})
	applyAll(&state, discovery(pr), now)
	gone := domain.PRKey{Host: "github.com", NodeID: "gone"}
	state.Dismiss(domain.TabMine, pr.Key)
	state.Dismiss(domain.TabMine, gone)
	state.Remember([]domain.PullRequest{{Key: gone, State: domain.StateClosed}})
	state.Prune()
	if dismissed := state.DismissedIn[domain.TabMine]; !dismissed[pr.Key] || !dismissed[gone] || len(dismissed) != 2 {
		t.Fatalf("unexpected dismissed set: %#v", dismissed)
	}
	if _, ok := state.Entities[gone]; !ok {
		t.Fatal("dismissed pull request entity was pruned")
	}
}

func TestUndismissRestoresPullRequest(t *testing.T) {
	state := New(domain.Account{Host: "github.com", Login: "me"})
	key := domain.PRKey{Host: "github.com", NodeID: "one"}
	state.Dismiss(domain.TabMine, key)
	state.Undismiss(domain.TabMine, key)
	if state.DismissedIn[domain.TabMine][key] {
		t.Fatal("pull request is still dismissed")
	}
}

func TestDismissalIsScopedToItsTab(t *testing.T) {
	state := New(domain.Account{Host: "github.com", Login: "me"})
	key := domain.PRKey{Host: "github.com", NodeID: "one"}
	state.Dismiss(domain.TabReview, key)
	if state.DismissedIn[domain.TabMine][key] || !state.DismissedIn[domain.TabReview][key] {
		t.Fatalf("dismissal leaked across tabs: %#v", state.DismissedIn)
	}
}

func TestMigrateDismissedAssignsLegacyDismissalsToListingTabs(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	state := New(domain.Account{Host: "github.com", Login: "me"})
	applyAll(&state, discovery(pr), now)
	orphan := domain.PRKey{Host: "github.com", NodeID: "orphan"}
	state.Dismissed = map[domain.PRKey]bool{pr.Key: true, orphan: true}
	state.MigrateDismissed()
	if !state.DismissedIn[domain.TabMine][pr.Key] || !state.DismissedIn[domain.TabMentions][pr.Key] || state.DismissedIn[domain.TabReview][pr.Key] {
		t.Fatalf("legacy dismissal not assigned to listing tabs: %#v", state.DismissedIn)
	}
	for tab := range state.DismissedIn {
		if state.DismissedIn[tab][orphan] {
			t.Fatal("unlisted legacy dismissal was assigned to a tab")
		}
	}
	if state.Dismissed != nil {
		t.Fatal("legacy dismissals were not cleared")
	}
}

func applyAll(state *State, items tabItems, now time.Time) {
	for tab := domain.Tab(0); tab < domain.TabCount; tab++ {
		state.Apply(tab, items[tab], len(items[tab]), false, now)
	}
	state.Baseline = true
}

func discovery(pr domain.PullRequest) tabItems {
	return tabItems{domain.TabMine: {pr}, domain.TabMentions: {pr}}
}

func samplePR(now time.Time) domain.PullRequest {
	return domain.PullRequest{
		Key: domain.PRKey{Host: "github.com", NodeID: "PR_1"}, Repository: "acme/api",
		Number: 42, Title: "Improve auth", URL: "https://github.com/acme/api/pull/42",
		HeadBranch: "feature/auth", BaseBranch: "main", HeadOID: "abc", State: domain.StateOpen,
		CreatedAt: now, UpdatedAt: now,
	}
}
