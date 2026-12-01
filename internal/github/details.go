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
