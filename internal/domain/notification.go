// Package domain defines GitHub inbox notifications about pull requests.
// FEATURE: Notifications
package domain

import "time"

type Notification struct {
	ID         string      `json:"id"`
	Reason     string      `json:"reason"`
	Unread     bool        `json:"unread"`
	UpdatedAt  time.Time   `json:"updatedAt"`
	Repository string      `json:"repository"`
	Number     int         `json:"number"`
	Title      string      `json:"title"`
	URL        string      `json:"url"`
	State      PRState     `json:"state"`
	PR         PullRequest `json:"-"`
}
