// Package github discovers pull requests with cursor-paginated GraphQL search.
// FEATURE: GitHub Retrieval
package github

import (
	"context"
	"fmt"
	"strings"
	"time"

	graphql "github.com/cli/shurcooL-graphql"
	"github.com/gennaro-tedesco/gh-glance/internal/domain"
)

const (
	pageSize         = 50
	maxSearchResults = 1000
)

type Discovery struct {
	ByTab      [domain.TabCount][]domain.PullRequest
	Total      [domain.TabCount]int
	Partial    [domain.TabCount]bool
	Rate       RateLimit
	FinishedAt time.Time
}

type RateLimit struct {
	Cost      int
	Remaining int
	ResetAt   time.Time
}

type TabDiscovery struct {
	Items   []domain.PullRequest
	Total   int
	Partial bool
	Rate    RateLimit
}

func (c *Client) Discover(ctx context.Context, login string, historyWindow time.Duration, allHistory, openOnly bool) (Discovery, error) {
	var result Discovery
	for tab := domain.Tab(0); tab < domain.TabCount; tab++ {
		found, err := c.DiscoverTab(ctx, login, tab, historyWindow, allHistory, openOnly)
		if err != nil {
			return Discovery{}, err
		}
		result.ByTab[tab] = found.Items
		result.Total[tab] = found.Total
		result.Partial[tab] = found.Partial
		result.Rate = found.Rate
	}
	result.FinishedAt = time.Now()
	return result, nil
}

func (c *Client) DiscoverTab(ctx context.Context, login string, tab domain.Tab, historyWindow time.Duration, allHistory, openOnly bool) (TabDiscovery, error) {
	qualifiers := [domain.TabCount]string{
		"is:pr author:" + login,
		"is:pr review-requested:" + login,
		"is:pr mentions:" + login,
	}
	if tab < 0 || tab >= domain.TabCount {
		return TabDiscovery{}, fmt.Errorf("invalid tab %d", tab)
	}
	qualifier := qualifiers[tab]
	if openOnly {
		qualifier += " is:open"
	}
	parts := []string{qualifier}
	if !allHistory {
		since := time.Now().Add(-historyWindow).Format("2006-01-02")
		parts = []string{qualifier + " updated:>=" + since}
	}
	var result TabDiscovery
	seen := make(map[domain.PRKey]bool)
	for _, part := range parts {
		items, total, partial, rate, err := c.search(ctx, part)
		if err != nil {
			return TabDiscovery{}, fmt.Errorf("%s: %w", tab, err)
		}
		for _, item := range items {
			if !seen[item.Key] {
				result.Items = append(result.Items, item)
				seen[item.Key] = true
			}
		}
		result.Total += total
		result.Partial = result.Partial || partial
		result.Rate = rate
	}
	return result, nil
}

func (c *Client) search(ctx context.Context, search string) ([]domain.PullRequest, int, bool, RateLimit, error) {
	var cursor *graphql.String
	items := make([]domain.PullRequest, 0, pageSize)
	total := 0
	rate := RateLimit{}
	for len(items) < maxSearchResults {
		query, err := c.searchPage(ctx, search+" sort:updated-desc", cursor)
		if err != nil {
			return nil, total, true, rate, err
		}
		total = query.Search.IssueCount
		rate = RateLimit{Cost: query.RateLimit.Cost, Remaining: query.RateLimit.Remaining, ResetAt: query.RateLimit.ResetAt}
		for _, node := range query.Search.Nodes {
			if node.PullRequest.ID != "" {
				items = append(items, node.PullRequest.toDomain(c.host))
			}
		}
		if !query.Search.PageInfo.HasNextPage {
			return items, total, len(items) < total, rate, nil
		}
		next := graphql.String(query.Search.PageInfo.EndCursor)
		cursor = &next
	}
	return items, total, true, rate, nil
}

type searchQuery struct {
	Search struct {
		IssueCount int
		PageInfo   struct {
			HasNextPage bool
			EndCursor   string
		}
		Nodes []struct {
			PullRequest summaryPullRequestDTO `graphql:"... on PullRequest"`
		}
	} `graphql:"search(query: $query, type: ISSUE, first: $first, after: $after)"`
	RateLimit struct {
		Cost      int
		Remaining int
		ResetAt   time.Time
	}
}

func (c *Client) searchPage(ctx context.Context, search string, after *graphql.String) (searchQuery, error) {
	var query searchQuery
	variables := map[string]any{
		"query": graphql.String(search),
		"first": graphql.Int(pageSize),
		"after": after,
	}
	err := c.query(ctx, "DiscoverPRs", &query, variables)
	return query, err
}

type summaryPullRequestDTO struct {
	ID             string
	Number         int
	Title          string
	URL            string
	State          string
	IsDraft        bool
	ReviewDecision string
	UpdatedAt      time.Time
	CreatedAt      time.Time
	ClosedAt       *time.Time
	MergedAt       *time.Time
	HeadRefName    string
	BaseRefName    string
	HeadRefOid     string
	Author         struct{ Login string }
	Repository     struct{ NameWithOwner string }
	Comments       struct{ TotalCount int }
}

func (value summaryPullRequestDTO) toDomain(host string) domain.PullRequest {
	return domain.PullRequest{
		Key: domain.PRKey{Host: host, NodeID: value.ID}, Repository: value.Repository.NameWithOwner,
		Number: value.Number, Title: clean(value.Title), URL: value.URL, HeadBranch: clean(value.HeadRefName),
		BaseBranch: clean(value.BaseRefName), HeadOID: value.HeadRefOid, Author: value.Author.Login,
		State: domain.PRState(value.State), Draft: value.IsDraft, ReviewDecision: domain.ReviewDecision(value.ReviewDecision),
		ConversationComments: value.Comments.TotalCount,
		CreatedAt:            value.CreatedAt, UpdatedAt: value.UpdatedAt, ClosedAt: value.ClosedAt, MergedAt: value.MergedAt,
	}
}

type pullRequestDTO struct {
	ID             string
	Number         int
	Title          string
	URL            string
	State          string
	IsDraft        bool
	ReviewDecision string
	UpdatedAt      time.Time
	CreatedAt      time.Time
	ClosedAt       *time.Time
	MergedAt       *time.Time
	HeadRefName    string
	BaseRefName    string
	HeadRefOid     string
	BodyText       string
	Author         struct{ Login string }
	Repository     struct{ NameWithOwner string }
	Comments       struct {
		TotalCount int
		PageInfo   struct{ HasPreviousPage bool }
		Nodes      []struct {
			ID        string
			URL       string
			UpdatedAt time.Time
			BodyText  string
			Author    struct{ Login string }
		}
	} `graphql:"comments(last: 20)"`
	Reviews struct {
		TotalCount int
		PageInfo   struct{ HasPreviousPage bool }
		Nodes      []struct {
			ID          string
			URL         string
			State       string
			SubmittedAt *time.Time
			BodyText    string
			Author      struct{ Login string }
		}
	} `graphql:"reviews(last: 20)"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *struct {
					Contexts struct {
						TotalCount int
						PageInfo   struct{ HasNextPage bool }
						Nodes      []checkContext
					} `graphql:"contexts(first: 100)"`
				}
			}
		}
	} `graphql:"commits(last: 1)"`
}

type checkContext struct {
	Typename      string        `graphql:"__typename"`
	CheckRun      checkRun      `graphql:"... on CheckRun"`
	StatusContext statusContext `graphql:"... on StatusContext"`
}

type checkRun struct {
	ID         string
	Name       string
	Status     string
	Conclusion string
	DetailsUrl string
}

type statusContext struct {
	ID        string
	Context   string
	State     string
	TargetUrl string
}

func (value pullRequestDTO) toDomain(host string) domain.PullRequest {
	return domain.PullRequest{
		Key: domain.PRKey{Host: host, NodeID: value.ID}, Repository: value.Repository.NameWithOwner,
		Number: value.Number, Title: clean(value.Title), URL: value.URL, HeadBranch: clean(value.HeadRefName),
		BaseBranch: clean(value.BaseRefName), HeadOID: value.HeadRefOid, Author: value.Author.Login,
		State: domain.PRState(value.State), Draft: value.IsDraft, ReviewDecision: domain.ReviewDecision(value.ReviewDecision),
		Checks: value.checkSummary(), CheckSnapshots: value.checkSnapshots(),
		CommentSnapshots: value.commentSnapshots(), ReviewSnapshots: value.reviewSnapshots(),
		ConversationComments: value.Comments.TotalCount, CommentsComplete: !value.Comments.PageInfo.HasPreviousPage,
		ReviewsComplete: !value.Reviews.PageInfo.HasPreviousPage,
		CreatedAt:       value.CreatedAt, UpdatedAt: value.UpdatedAt, ClosedAt: value.ClosedAt, MergedAt: value.MergedAt,
		Body: cleanText(value.BodyText),
	}
}

func (value pullRequestDTO) commentSnapshots() []domain.CommentSnapshot {
	result := make([]domain.CommentSnapshot, 0, len(value.Comments.Nodes))
	for _, comment := range value.Comments.Nodes {
		result = append(result, domain.CommentSnapshot{
			ID: comment.ID, Actor: comment.Author.Login, URL: comment.URL, UpdatedAt: comment.UpdatedAt,
			Body: cleanText(comment.BodyText),
		})
	}
	return result
}

func (value pullRequestDTO) reviewSnapshots() []domain.ReviewSnapshot {
	result := make([]domain.ReviewSnapshot, 0, len(value.Reviews.Nodes))
	for _, review := range value.Reviews.Nodes {
		if review.SubmittedAt == nil {
			continue
		}
		result = append(result, domain.ReviewSnapshot{
			ID: review.ID, Actor: review.Author.Login, URL: review.URL,
			State: review.State, SubmittedAt: *review.SubmittedAt, Body: cleanText(review.BodyText),
		})
	}
	return result
}

func (value pullRequestDTO) checkSnapshots() []domain.CheckSnapshot {
	if len(value.Commits.Nodes) == 0 || value.Commits.Nodes[0].Commit.StatusCheckRollup == nil {
		return nil
	}
	contexts := value.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts.Nodes
	result := make([]domain.CheckSnapshot, 0, len(contexts))
	for _, context := range contexts {
		if context.Typename == "CheckRun" {
			result = append(result, domain.CheckSnapshot{
				ID: context.CheckRun.ID, Name: clean(context.CheckRun.Name), Status: context.CheckRun.Status,
				Conclusion: context.CheckRun.Conclusion, URL: context.CheckRun.DetailsUrl, HeadOID: value.HeadRefOid,
			})
		} else {
			result = append(result, domain.CheckSnapshot{
				ID: context.StatusContext.ID, Name: clean(context.StatusContext.Context),
				Status: context.StatusContext.State, URL: context.StatusContext.TargetUrl, HeadOID: value.HeadRefOid,
			})
		}
	}
	return result
}

func (value pullRequestDTO) checkSummary() domain.CheckSummary {
	if len(value.Commits.Nodes) == 0 || value.Commits.Nodes[0].Commit.StatusCheckRollup == nil {
		return domain.CheckSummary{}
	}
	contexts := value.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts
	summary := domain.CheckSummary{Available: true, Complete: !contexts.PageInfo.HasNextPage}
	for _, context := range contexts.Nodes {
		if context.Typename == "CheckRun" {
			classifyCheck(&summary, context.CheckRun.Status, context.CheckRun.Conclusion)
		} else {
			classifyStatus(&summary, context.StatusContext.State)
		}
	}
	return summary
}

func classifyCheck(summary *domain.CheckSummary, status, conclusion string) {
	if status != "COMPLETED" {
		summary.Pending++
		return
	}
	switch {
	case conclusion == "SUCCESS":
		summary.Passed++
	case domain.CheckFailed(conclusion):
		summary.Failed++
	default:
		summary.Other++
	}
}

func classifyStatus(summary *domain.CheckSummary, state string) {
	switch state {
	case "SUCCESS":
		summary.Passed++
	case "FAILURE", "ERROR":
		summary.Failed++
	case "PENDING", "EXPECTED":
		summary.Pending++
	default:
		summary.Other++
	}
}

func clean(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, value)
}

func cleanText(value string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, value))
}
