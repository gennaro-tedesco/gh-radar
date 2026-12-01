// Package domain defines activity events shared across every tab.
// FEATURE: Activity Feed
package domain

import "time"

type ActivityKind string

const (
	ActivityNewPR      ActivityKind = "new_pr"
	ActivityComment    ActivityKind = "comment"
	ActivityReview     ActivityKind = "review"
	ActivityCheck      ActivityKind = "check"
	ActivityLifecycle  ActivityKind = "lifecycle"
	ActivityHeadCommit ActivityKind = "head_commit"
	ActivityRequest    ActivityKind = "review_request"
)

type Activity struct {
	ID         string       `json:"id"`
	PR         PRKey        `json:"pr"`
	Kind       ActivityKind `json:"kind"`
	SubjectID  string       `json:"subjectId,omitempty"`
	Actor      string       `json:"actor,omitempty"`
	Summary    string       `json:"summary"`
	URL        string       `json:"url"`
	OccurredAt *time.Time   `json:"occurredAt,omitempty"`
	DetectedAt time.Time    `json:"detectedAt"`
	Read       bool         `json:"read"`
}
