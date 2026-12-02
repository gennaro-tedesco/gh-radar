// Package github retrieves the effective viewer and visible organizations.
// FEATURE: Account Discovery
package github

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"

	"github.com/cli/go-gh/v2/pkg/api"
	graphql "github.com/cli/shurcooL-graphql"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
)

func (c *Client) Identity(ctx context.Context) (domain.Account, error) {
	var query struct {
		Viewer struct {
			ID    string
			Login string
			Name  string
		}
	}
	if err := c.query(ctx, "ViewerIdentity", &query, nil); err != nil {
		return domain.Account{}, err
	}
	return domain.Account{Host: c.host, ID: query.Viewer.ID, Login: query.Viewer.Login, Name: query.Viewer.Name}, nil
}

func (c *Client) Organizations(ctx context.Context) ([]domain.Organization, error) {
	found := map[string]*domain.Organization{}
	if err := c.memberships(ctx, found); err != nil {
		return nil, err
	}
	if err := c.repositoryOrganizations(ctx, found); err != nil {
		return nil, err
	}
	result := make([]domain.Organization, 0, len(found))
	for _, organization := range found {
		result = append(result, *organization)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Login < result[j].Login })
	return result, nil
}

func (c *Client) memberships(ctx context.Context, found map[string]*domain.Organization) error {
	for page := 1; ; page++ {
		var values []struct {
			Login string `json:"login"`
		}
		path := fmt.Sprintf("user/orgs?per_page=100&page=%d", page)
		if err := c.rest.DoWithContext(ctx, http.MethodGet, path, nil, &values); err != nil {
			return authHint(c.host, err)
		}
		for _, value := range values {
			entry := ensureOrganization(found, value.Login)
			entry.ViaMembership = true
		}
		if len(values) < 100 {
			return nil
		}
	}
}

func (c *Client) repositoryOrganizations(ctx context.Context, found map[string]*domain.Organization) error {
	affiliation := url.QueryEscape("owner,collaborator,organization_member")
	for page := 1; ; page++ {
		var values []struct {
			Owner struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"owner"`
		}
		path := fmt.Sprintf("user/repos?affiliation=%s&per_page=100&page=%d", affiliation, page)
		if err := c.rest.DoWithContext(ctx, http.MethodGet, path, nil, &values); err != nil {
			return authHint(c.host, err)
		}
		for _, value := range values {
			if value.Owner.Type != "Organization" {
				continue
			}
			entry := ensureOrganization(found, value.Owner.Login)
			entry.ViaRepository = true
			entry.RepositoryAccess++
		}
		if len(values) < 100 {
			return nil
		}
	}
}

func (c *Client) Repositories(ctx context.Context) ([]domain.Repository, error) {
	var result []domain.Repository
	var after *graphql.String
	for {
		var query struct {
			Viewer struct {
				Repositories struct {
					PageInfo struct {
						HasNextPage bool
						EndCursor   string
					}
					Nodes []struct {
						NameWithOwner string
						URL           string
						Owner         struct{ Login string }
					}
				} `graphql:"repositories(first: 100, after: $after, affiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER], ownerAffiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER])"`
			}
		}
		if err := c.query(ctx, "ViewerRepositories", &query, map[string]any{"after": after}); err != nil {
			return nil, err
		}
		page := query.Viewer.Repositories
		for _, node := range page.Nodes {
			result = append(result, domain.Repository{FullName: node.NameWithOwner, Owner: node.Owner.Login, URL: node.URL})
		}
		if !page.PageInfo.HasNextPage {
			return result, nil
		}
		next := graphql.String(page.PageInfo.EndCursor)
		after = &next
	}
}

func (c *Client) Readme(ctx context.Context, fullName string) (string, error) {
	var value struct {
		Content string `json:"content"`
	}
	if err := c.rest.DoWithContext(ctx, http.MethodGet, "repos/"+fullName+"/readme", nil, &value); err != nil {
		var httpErr *api.HTTPError
		if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
			return "", nil
		}
		return "", authHint(c.host, err)
	}
	body, err := base64.StdEncoding.DecodeString(value.Content)
	if err != nil {
		return "", err
	}
	return cleanText(string(body)), nil
}

func ensureOrganization(found map[string]*domain.Organization, login string) *domain.Organization {
	if found[login] == nil {
		found[login] = &domain.Organization{Login: login}
	}
	return found[login]
}
