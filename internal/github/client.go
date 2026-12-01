// Package github provides explicit-host authenticated GitHub API operations.
// FEATURE: GitHub Retrieval
package github

import (
	"context"
	"fmt"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
)

type Client struct {
	host    string
	graphql *api.GraphQLClient
	rest    *api.RESTClient
}

func NewClient(host string) (*Client, error) {
	options := api.ClientOptions{Host: host, Timeout: 25 * time.Second, LogIgnoreEnv: true}
	graphqlClient, err := api.NewGraphQLClient(options)
	if err != nil {
		return nil, err
	}
	restClient, err := api.NewRESTClient(options)
	if err != nil {
		return nil, err
	}
	return &Client{host: host, graphql: graphqlClient, rest: restClient}, nil
}

func (c *Client) Host() string {
	return c.host
}

func authHint(host string, err error) error {
	return fmt.Errorf("%w; verify credentials with: gh auth status --hostname %s", err, host)
}

func (c *Client) query(ctx context.Context, name string, target any, variables map[string]any) error {
	if err := c.graphql.QueryWithContext(ctx, name, target, variables); err != nil {
		return authHint(c.host, err)
	}
	return nil
}
