// Package github tests sanitization and conservative check classification.
// FEATURE: GitHub Retrieval
package github

import (
	"testing"
)

func TestCheckClassificationNeverTreatsUnknownAsSuccess(t *testing.T) {
	dto := pullRequestDTO{}
	rollup := struct {
		Contexts struct {
			TotalCount int
			PageInfo   struct{ HasNextPage bool }
			Nodes      []checkContext
		} `graphql:"contexts(first: 100)"`
	}{}
	rollup.Contexts.Nodes = []checkContext{
		{Typename: "CheckRun", CheckRun: checkRun{Status: "COMPLETED", Conclusion: "SUCCESS"}},
		{Typename: "CheckRun", CheckRun: checkRun{Status: "COMPLETED", Conclusion: "MYSTERY"}},
		{Typename: "CheckRun", CheckRun: checkRun{Status: "IN_PROGRESS"}},
		{Typename: "StatusContext", StatusContext: statusContext{State: "FAILURE"}},
	}
	dto.Commits.Nodes = append(dto.Commits.Nodes, struct {
		Commit struct {
			StatusCheckRollup *struct {
				Contexts struct {
					TotalCount int
					PageInfo   struct{ HasNextPage bool }
					Nodes      []checkContext
				} `graphql:"contexts(first: 100)"`
			}
		}
	}{})
	dto.Commits.Nodes[0].Commit.StatusCheckRollup = &rollup
	got := dto.checkSummary()
	if got.Passed != 1 || got.Other != 1 || got.Pending != 1 || got.Failed != 1 {
		t.Fatalf("unexpected summary: %#v", got)
	}
}

func TestCleanRemovesTerminalControls(t *testing.T) {
	got := clean("hello\x1b[31m\nworld")
	if got != "hello[31m world" {
		t.Fatalf("got %q", got)
	}
}

func TestCleanRemovesC1Controls(t *testing.T) {
	for input, want := range map[string]string{
		"a\u009b31mb":     "a31mb",
		"a\u009d0;titleb": "a0;titleb",
		"a\u0080b\u009fc": "abc",
		"café":            "café",
	} {
		if got := clean(input); got != want {
			t.Fatalf("clean(%q) = %q, want %q", input, got, want)
		}
	}
}
