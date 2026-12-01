// Package github retrieves the effective viewer and visible organizations.
// FEATURE: Account Discovery
package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"

	"github.com/gennaro-tedesco/gh-glance/internal/domain"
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

func ensureOrganization(found map[string]*domain.Organization, login string) *domain.Organization {
	if found[login] == nil {
		found[login] = &domain.Organization{Login: login}
	}
	return found[login]
}
