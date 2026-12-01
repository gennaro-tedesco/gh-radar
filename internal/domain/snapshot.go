// Package domain defines persisted activity source metadata without private bodies.
// FEATURE: Activity Detection
package domain

import "time"

type CommentSnapshot struct {
	ID        string    `json:"id"`
	Actor     string    `json:"actor,omitempty"`
	URL       string    `json:"url,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
	Body      string    `json:"-"`
}

type ReviewSnapshot struct {
	ID          string    `json:"id"`
	Actor       string    `json:"actor,omitempty"`
	URL         string    `json:"url,omitempty"`
	State       string    `json:"state"`
	SubmittedAt time.Time `json:"submittedAt"`
	Body        string    `json:"-"`
}

type CheckSnapshot struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url,omitempty"`
	HeadOID    string `json:"headOid"`
}
