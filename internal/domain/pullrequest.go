// Package domain defines API-independent application entities.
// FEATURE: Pull Request Domain
package domain

import (
	"fmt"
	"strings"
	"time"
)

type PRState string

const (
	StateOpen   PRState = "OPEN"
	StateClosed PRState = "CLOSED"
	StateMerged PRState = "MERGED"
)

type ReviewDecision string

const (
	ReviewApproved         ReviewDecision = "APPROVED"
	ReviewChangesRequested ReviewDecision = "CHANGES_REQUESTED"
	ReviewRequired         ReviewDecision = "REVIEW_REQUIRED"
)

type Tab int

const (
	TabMine Tab = iota
	TabReview
	TabMentions
	TabCount
)

func (t Tab) String() string {
	switch t {
	case TabMine:
		return "My PRs"
	case TabReview:
		return "Review requested"
	case TabMentions:
		return "Mentions"
	default:
		return "Unknown"
	}
}

type PRKey struct {
	Host   string `json:"host"`
	NodeID string `json:"nodeId"`
}

func (k PRKey) String() string {
	return k.Host + ":" + k.NodeID
}

func (k PRKey) MarshalText() ([]byte, error) {
	return []byte(k.Host + "\x00" + k.NodeID), nil
}

func (k *PRKey) UnmarshalText(value []byte) error {
	parts := strings.SplitN(string(value), "\x00", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid pull request key")
	}
	k.Host, k.NodeID = parts[0], parts[1]
	return nil
}

type CheckSummary struct {
	Passed    int  `json:"passed"`
	Failed    int  `json:"failed"`
	Pending   int  `json:"pending"`
	Other     int  `json:"other"`
	Complete  bool `json:"complete"`
	Available bool `json:"available"`
}

func CheckFailed(conclusion string) bool {
	switch conclusion {
	case "FAILURE", "ERROR", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "STALE":
		return true
	}
	return false
}

type PullRequest struct {
	Key                  PRKey             `json:"key"`
	Repository           string            `json:"repository"`
	Number               int               `json:"number"`
	Title                string            `json:"title"`
	URL                  string            `json:"url"`
	HeadBranch           string            `json:"headBranch"`
	BaseBranch           string            `json:"baseBranch"`
	HeadOID              string            `json:"headOid"`
	Author               string            `json:"author"`
	State                PRState           `json:"state"`
	Draft                bool              `json:"draft"`
	ReviewDecision       ReviewDecision    `json:"reviewDecision"`
	Checks               CheckSummary      `json:"checks"`
	CheckSnapshots       []CheckSnapshot   `json:"checkSnapshots,omitempty"`
	CommentSnapshots     []CommentSnapshot `json:"commentSnapshots,omitempty"`
	ReviewSnapshots      []ReviewSnapshot  `json:"reviewSnapshots,omitempty"`
	ConversationComments int               `json:"conversationComments"`
	CommentsComplete     bool              `json:"commentsComplete"`
	ReviewsComplete      bool              `json:"reviewsComplete"`
	CreatedAt            time.Time         `json:"createdAt"`
	UpdatedAt            time.Time         `json:"updatedAt"`
	ClosedAt             *time.Time        `json:"closedAt,omitempty"`
	MergedAt             *time.Time        `json:"mergedAt,omitempty"`
	ClosedBy             string            `json:"closedBy,omitempty"`
	Body                 string            `json:"-"`
}

func (p PullRequest) Description() string {
	return fmt.Sprintf("%s / %s #%d %s", p.Repository, p.HeadBranch, p.Number, p.Title)
}

func (p PullRequest) FilterValue() string {
	return strings.Join([]string{
		p.Title,
		p.Repository,
		p.HeadBranch,
		p.BaseBranch,
		p.Author,
		fmt.Sprintf("#%d %d", p.Number, p.Number),
	}, " ")
}

func (p PullRequest) StatusLabel() string {
	if p.State == StateMerged {
		return "Merged"
	}
	if p.State == StateClosed {
		return "Closed"
	}
	if p.Draft {
		return "Draft"
	}
	switch p.ReviewDecision {
	case ReviewApproved:
		return "Open · Approved"
	case ReviewChangesRequested:
		return "Open · Changes requested"
	default:
		return "Open"
	}
}
