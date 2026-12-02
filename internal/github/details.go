// Package github hydrates bounded pull-request detail batches after discovery.
// FEATURE: GitHub Retrieval
package github

import (
	"context"
	"fmt"

	graphql "github.com/cli/shurcooL-graphql"
	"github.com/gennaro-tedesco/gh-glance/internal/domain"
)

const (
	DetailBatchSize      = 25
	DescriptionBatchSize = 50
)

func (c *Client) Hydrate(ctx context.Context, nodeIDs []string) ([]domain.PullRequest, map[string]string, error) {
	ids, err := batchIDs(nodeIDs, DetailBatchSize)
	if err != nil || len(ids) == 0 {
		return nil, nil, err
	}
	var query struct {
		Nodes []struct {
			PullRequest pullRequestDTO `graphql:"... on PullRequest"`
		} `graphql:"nodes(ids: $ids)"`
	}
	if err := c.query(ctx, "HydratePullRequests", &query, map[string]any{"ids": ids}); err != nil {
		return nil, nil, err
	}
	items := make([]domain.PullRequest, 0, len(query.Nodes))
	bodies := make(map[string]string, len(query.Nodes))
	for _, node := range query.Nodes {
		if node.PullRequest.ID != "" {
			items = append(items, node.PullRequest.toDomain(c.host))
			bodies[node.PullRequest.ID] = cleanText(node.PullRequest.Body)
		}
	}
	return items, bodies, nil
}

func (c *Client) ClosedBy(ctx context.Context, nodeID string) (string, error) {
	var query struct {
		Node struct {
			PullRequest struct {
				State         string
				MergedBy      *struct{ Login string }
				TimelineItems struct {
					Nodes []struct {
						ClosedEvent struct {
							Actor struct{ Login string }
						} `graphql:"... on ClosedEvent"`
					}
				} `graphql:"timelineItems(itemTypes: [CLOSED_EVENT], last: 1)"`
			} `graphql:"... on PullRequest"`
		} `graphql:"node(id: $id)"`
	}
	if err := c.query(ctx, "PullRequestClosedBy", &query, map[string]any{"id": graphql.ID(nodeID)}); err != nil {
		return "", err
	}
	pr := query.Node.PullRequest
	if pr.State == string(domain.StateMerged) && pr.MergedBy != nil {
		return pr.MergedBy.Login, nil
	}
	if len(pr.TimelineItems.Nodes) > 0 {
		return pr.TimelineItems.Nodes[0].ClosedEvent.Actor.Login, nil
	}
	return "", nil
}

func (c *Client) Descriptions(ctx context.Context, nodeIDs []string) (map[string]string, error) {
	ids, err := batchIDs(nodeIDs, DescriptionBatchSize)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var query struct {
		Nodes []struct {
			PullRequest struct {
				ID   string
				Body string
			} `graphql:"... on PullRequest"`
		} `graphql:"nodes(ids: $ids)"`
	}
	if err := c.query(ctx, "PullRequestDescriptions", &query, map[string]any{"ids": ids}); err != nil {
		return nil, err
	}
	result := make(map[string]string, len(query.Nodes))
	for _, node := range query.Nodes {
		if node.PullRequest.ID != "" {
			result[node.PullRequest.ID] = cleanText(node.PullRequest.Body)
		}
	}
	return result, nil
}

func batchIDs(nodeIDs []string, limit int) ([]graphql.ID, error) {
	if len(nodeIDs) > limit {
		return nil, fmt.Errorf("batch of %d pull requests exceeds %d", len(nodeIDs), limit)
	}
	ids := make([]graphql.ID, len(nodeIDs))
	for index, id := range nodeIDs {
		ids[index] = graphql.ID(id)
	}
	return ids, nil
}
