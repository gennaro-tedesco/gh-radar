// Package github hydrates bounded pull-request detail batches after discovery.
// FEATURE: GitHub Retrieval
package github

import (
	"context"
	"errors"

	graphql "github.com/cli/shurcooL-graphql"
	"github.com/gennaro-tedesco/gh-glance/internal/domain"
)

const detailBatchSize = 10

func (c *Client) Hydrate(ctx context.Context, nodeIDs []string) ([]domain.PullRequest, error) {
	if len(nodeIDs) == 0 {
		return nil, nil
	}
	if len(nodeIDs) > detailBatchSize {
		return nil, errors.New("detail batch exceeds 10 pull requests")
	}
	ids := make([]graphql.ID, len(nodeIDs))
	for index, id := range nodeIDs {
		ids[index] = graphql.ID(id)
	}
	var query struct {
		Nodes []struct {
			PullRequest pullRequestDTO `graphql:"... on PullRequest"`
		} `graphql:"nodes(ids: $ids)"`
	}
	if err := c.query(ctx, "HydratePullRequests", &query, map[string]any{"ids": ids}); err != nil {
		return nil, err
	}
	result := make([]domain.PullRequest, 0, len(query.Nodes))
	for _, node := range query.Nodes {
		if node.PullRequest.ID != "" {
			result = append(result, node.PullRequest.toDomain(c.host))
		}
	}
	return result, nil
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

const DescriptionBatchSize = 50

func (c *Client) Descriptions(ctx context.Context, nodeIDs []string) (map[string]string, error) {
	if len(nodeIDs) == 0 {
		return nil, nil
	}
	if len(nodeIDs) > DescriptionBatchSize {
		return nil, errors.New("description batch exceeds 50 pull requests")
	}
	ids := make([]graphql.ID, len(nodeIDs))
	for index, id := range nodeIDs {
		ids[index] = graphql.ID(id)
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
