package domain

import (
	"testing"
	"time"
)

func TestApprovedFollowsLatestOpinionatedReviewPerActor(t *testing.T) {
	base := time.Now()
	review := func(actor, state string, minutes int) ReviewSnapshot {
		return ReviewSnapshot{Actor: actor, State: state, SubmittedAt: base.Add(time.Duration(minutes) * time.Minute)}
	}
	cases := map[string][]ReviewSnapshot{
		"approved":                    {review("a", "APPROVED", 0)},
		"approved with other blocked": {review("a", "APPROVED", 0), review("b", "CHANGES_REQUESTED", 1)},
		"comment keeps approval":      {review("a", "APPROVED", 0), review("a", "COMMENTED", 1)},
		"reapproved":                  {review("a", "CHANGES_REQUESTED", 0), review("a", "APPROVED", 1)},
	}
	for name, reviews := range cases {
		if !(PullRequest{ReviewSnapshots: reviews}).Approved() {
			t.Fatalf("%s: expected approved", name)
		}
	}
	rejected := map[string][]ReviewSnapshot{
		"none":                   nil,
		"comment only":           {review("a", "COMMENTED", 0)},
		"changes after approval": {review("a", "APPROVED", 0), review("a", "CHANGES_REQUESTED", 1)},
		"dismissed":              {review("a", "APPROVED", 0), review("a", "DISMISSED", 1)},
		"out of order":           {review("a", "CHANGES_REQUESTED", 1), review("a", "APPROVED", 0)},
	}
	for name, reviews := range rejected {
		if (PullRequest{ReviewSnapshots: reviews}).Approved() {
			t.Fatalf("%s: expected not approved", name)
		}
	}
}

func TestStatusLabelReportsApprovalFromReviews(t *testing.T) {
	approved := PullRequest{State: StateOpen, ReviewSnapshots: []ReviewSnapshot{{Actor: "a", State: "APPROVED", SubmittedAt: time.Now()}}}
	if got := approved.StatusLabel(); got != "Open · Approved" {
		t.Fatalf("label = %q", got)
	}
	approved.Draft = true
	if got := approved.StatusLabel(); got != "Draft" {
		t.Fatalf("draft label = %q", got)
	}
}
