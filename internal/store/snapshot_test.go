// Package store tests stable source-ID activity detection.
// FEATURE: Activity Detection
package store

import (
	"testing"
	"time"

	"github.com/gennaro-tedesco/gh-glance/internal/domain"
)

func TestNewCommentIDDetectedWhenCountIsUnchanged(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	pr.ConversationComments = 1
	pr.CommentSnapshots = []domain.CommentSnapshot{{ID: "old", UpdatedAt: now}}
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery(pr, now), now)

	pr.CommentSnapshots = []domain.CommentSnapshot{{ID: "new", Actor: "reviewer", URL: "https://example/comment", UpdatedAt: now.Add(time.Minute)}}
	state.Apply(discovery(pr, now.Add(time.Minute)), now.Add(time.Minute))
	if len(state.Activities) != 1 {
		t.Fatalf("got %d events", len(state.Activities))
	}
	event := state.Activities[0]
	if event.SubjectID != "new" || event.URL != "https://example/comment" {
		t.Fatalf("event did not retain exact source: %#v", event)
	}
}

func TestCheckFailureOnNewHeadIsDetected(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	pr.CheckSnapshots = []domain.CheckSnapshot{{ID: "check", Name: "test", Status: "COMPLETED", Conclusion: "SUCCESS", HeadOID: "abc"}}
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery(pr, now), now)

	pr.HeadOID = "def"
	pr.CheckSnapshots = []domain.CheckSnapshot{{ID: "check", Name: "test", Status: "COMPLETED", Conclusion: "FAILURE", HeadOID: "def"}}
	state.Apply(discovery(pr, now.Add(time.Minute)), now.Add(time.Minute))
	foundCheck := false
	foundHead := false
	for _, event := range state.Activities {
		foundCheck = foundCheck || event.Kind == domain.ActivityCheck
		foundHead = foundHead || event.Kind == domain.ActivityHeadCommit
	}
	if !foundCheck || !foundHead {
		t.Fatalf("missing check or head activity: %#v", state.Activities)
	}
}

func TestOnlyImportantCheckChangesCreateActivity(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	pr.Checks = domain.CheckSummary{Pending: 2, Available: true, Complete: true}
	pr.CheckSnapshots = []domain.CheckSnapshot{
		{ID: "a", Name: "a", Status: "IN_PROGRESS", HeadOID: "abc"},
		{ID: "b", Name: "b", Status: "IN_PROGRESS", HeadOID: "abc"},
	}
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery(pr, now), now)

	pr.Checks = domain.CheckSummary{Passed: 1, Other: 1, Available: true, Complete: true}
	pr.CheckSnapshots = []domain.CheckSnapshot{
		{ID: "a", Name: "a", Status: "COMPLETED", Conclusion: "SUCCESS", HeadOID: "abc"},
		{ID: "b", Name: "b", Status: "COMPLETED", Conclusion: "NEUTRAL", HeadOID: "abc"},
	}
	state.Apply(discovery(pr, now.Add(time.Minute)), now.Add(time.Minute))
	if len(state.Activities) != 0 {
		t.Fatalf("success and neutral results created activity: %#v", state.Activities)
	}

	pr.Checks = domain.CheckSummary{Passed: 1, Failed: 1, Available: true, Complete: true}
	pr.CheckSnapshots = []domain.CheckSnapshot{
		{ID: "a", Name: "a", Status: "COMPLETED", Conclusion: "SUCCESS", HeadOID: "abc"},
		{ID: "b", Name: "b", Status: "COMPLETED", Conclusion: "FAILURE", HeadOID: "abc"},
	}
	state.Apply(discovery(pr, now.Add(2*time.Minute)), now.Add(2*time.Minute))
	if len(state.Activities) != 1 || state.Activities[0].Summary != "b: FAILURE" {
		t.Fatalf("failure not reported once: %#v", state.Activities)
	}

	pr.Checks = domain.CheckSummary{Passed: 2, Available: true, Complete: true}
	pr.CheckSnapshots = []domain.CheckSnapshot{
		{ID: "a", Name: "a", Status: "COMPLETED", Conclusion: "SUCCESS", HeadOID: "abc"},
		{ID: "b", Name: "b", Status: "COMPLETED", Conclusion: "SUCCESS", HeadOID: "abc"},
	}
	state.Apply(discovery(pr, now.Add(3*time.Minute)), now.Add(3*time.Minute))
	if len(state.Activities) != 2 || state.Activities[0].Summary != "Checks passing again" {
		t.Fatalf("recovery not reported: %#v", state.Activities)
	}
}

func TestIncompleteSummaryPreservesCheckStateWithoutActivity(t *testing.T) {
	now := time.Now()
	pr := samplePR(now)
	pr.Checks = domain.CheckSummary{Passed: 3, Available: true, Complete: true}
	pr.CheckSnapshots = []domain.CheckSnapshot{{ID: "check", Status: "COMPLETED", Conclusion: "SUCCESS", HeadOID: "abc"}}
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery(pr, now), now)

	summary := pr
	summary.Checks = domain.CheckSummary{}
	summary.CheckSnapshots = nil
	state.Apply(discovery(summary, now.Add(time.Minute)), now.Add(time.Minute))
	if len(state.Activities) != 0 {
		t.Fatalf("incomplete summary created activity: %#v", state.Activities)
	}
	if !state.Entities[pr.Key].Checks.Available {
		t.Fatal("last complete check state was discarded")
	}
}

func TestFirstDetailHydrationEstablishesBaselineWithoutFlooding(t *testing.T) {
	now := time.Now()
	summary := samplePR(now)
	state := New(domain.Account{Host: "github.com", Login: "me"})
	state.Apply(discovery(summary, now), now)

	detail := summary
	detail.Checks = domain.CheckSummary{Passed: 1, Available: true, Complete: true}
	detail.CheckSnapshots = []domain.CheckSnapshot{{ID: "check", Status: "COMPLETED", Conclusion: "SUCCESS", HeadOID: "abc"}}
	detail.CommentSnapshots = []domain.CommentSnapshot{{ID: "comment", Actor: "reviewer", UpdatedAt: now}}
	detail.CommentsComplete = true
	state.MergeDetails([]domain.PullRequest{detail}, now.Add(time.Second))
	if len(state.Activities) != 0 {
		t.Fatalf("first hydration created historical activity: %#v", state.Activities)
	}
}
