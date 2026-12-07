// Package github reads the GitHub notification inbox for pull requests.
// FEATURE: Notifications
package github

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	graphql "github.com/cli/shurcooL-graphql"
	"github.com/gennaro-tedesco/gh-radar/internal/domain"
)

const NotificationLimit = 20

type notificationDTO struct {
	ID        string    `json:"id"`
	Reason    string    `json:"reason"`
	Unread    bool      `json:"unread"`
	UpdatedAt time.Time `json:"updated_at"`
	Subject   struct {
		Title string `json:"title"`
		URL   string `json:"url"`
		Type  string `json:"type"`
	} `json:"subject"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

type notificationTarget struct {
	notification notificationDTO
	owner, name  string
	number       int
}

func (c *Client) Notifications(ctx context.Context) ([]domain.Notification, map[string]string, error) {
	var values []notificationDTO
	if err := c.rest.DoWithContext(ctx, http.MethodGet, "notifications?all=true&per_page=50", nil, &values); err != nil {
		return nil, nil, authHint(c.host, err)
	}
	sort.SliceStable(values, func(i, j int) bool { return values[i].UpdatedAt.After(values[j].UpdatedAt) })
	targets := make([]notificationTarget, 0, NotificationLimit)
	for _, value := range values {
		if value.Subject.Type != "PullRequest" {
			continue
		}
		owner, name, found := strings.Cut(value.Repository.FullName, "/")
		number, err := strconv.Atoi(value.Subject.URL[strings.LastIndex(value.Subject.URL, "/")+1:])
		if !found || err != nil {
			continue
		}
		targets = append(targets, notificationTarget{notification: value, owner: owner, name: name, number: number})
		if len(targets) == NotificationLimit {
			break
		}
	}
	if len(targets) == 0 {
		return nil, nil, nil
	}
	fields := make([]reflect.StructField, len(targets))
	variables := make(map[string]any, 3*len(targets))
	for index, target := range targets {
		repository := reflect.StructOf([]reflect.StructField{{
			Name: "PullRequest",
			Type: reflect.TypeFor[pullRequestDTO](),
			Tag:  reflect.StructTag(fmt.Sprintf(`graphql:"pullRequest(number: $n%d)"`, index)),
		}})
		fields[index] = reflect.StructField{
			Name: fmt.Sprintf("P%d", index),
			Type: repository,
			Tag:  reflect.StructTag(fmt.Sprintf(`graphql:"p%d: repository(owner: $o%d, name: $r%d)"`, index, index, index)),
		}
		variables[fmt.Sprintf("o%d", index)] = graphql.String(target.owner)
		variables[fmt.Sprintf("r%d", index)] = graphql.String(target.name)
		variables[fmt.Sprintf("n%d", index)] = graphql.Int(target.number)
	}
	query := reflect.New(reflect.StructOf(fields))
	if err := c.query(ctx, "NotificationPullRequests", query.Interface(), variables); err != nil {
		return nil, nil, err
	}
	result := make([]domain.Notification, 0, len(targets))
	bodies := make(map[string]string, len(targets))
	for index, target := range targets {
		dto := query.Elem().Field(index).Field(0).Interface().(pullRequestDTO)
		pr := dto.toDomain(c.host)
		result = append(result, domain.Notification{
			ID: target.notification.ID, Reason: target.notification.Reason, Unread: target.notification.Unread,
			UpdatedAt: target.notification.UpdatedAt, Repository: pr.Repository, Number: pr.Number,
			Title: pr.Title, URL: pr.URL, State: pr.State, PR: pr,
		})
		bodies[dto.ID] = cleanText(dto.Body)
	}
	return result, bodies, nil
}
