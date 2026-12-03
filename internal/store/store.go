// Package store owns normalized pull requests, tab membership, and activity.
// FEATURE: Normalized Store
package store

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"

	"github.com/gennaro-tedesco/gh-radar/internal/domain"
)

type State struct {
	Account      domain.Account                         `json:"account"`
	Entities     map[domain.PRKey]domain.PullRequest    `json:"entities"`
	Tabs         [domain.TabCount][]domain.PRKey        `json:"tabs"`
	Activities   []domain.Activity                      `json:"activities"`
	Baseline     bool                                   `json:"baseline"`
	Transition   uint64                                 `json:"transition"`
	LastSuccess  time.Time                              `json:"lastSuccess"`
	Partial      [domain.TabCount]bool                  `json:"partial"`
	Total        [domain.TabCount]int                   `json:"total"`
	Descriptions map[domain.PRKey]string                `json:"descriptions,omitempty"`
	Dismissed    map[domain.PRKey]bool                  `json:"dismissed,omitempty"`
	DismissedIn  [domain.TabCount]map[domain.PRKey]bool `json:"dismissedIn"`
	Repositories []domain.Repository                    `json:"repositories,omitempty"`
}

func New(account domain.Account) State {
	return State{Account: account, Entities: make(map[domain.PRKey]domain.PullRequest)}
}

func (s *State) Apply(tab domain.Tab, items []domain.PullRequest, total int, partial bool, now time.Time) {
	if s.Entities == nil {
		s.Entities = make(map[domain.PRKey]domain.PullRequest)
	}
	incoming := make(map[domain.PRKey]domain.PullRequest, len(items))
	membership := make([]domain.PRKey, 0, len(items))
	for _, pr := range items {
		if _, seen := incoming[pr.Key]; !seen {
			membership = append(membership, pr.Key)
		}
		incoming[pr.Key] = pr
	}
	if s.Baseline && tab == domain.TabReview {
		s.detectReviewChanges(membership, incoming, now)
	}
	if tab == domain.TabMentions {
		s.retainMentionHistory(&membership, incoming, now)
	}
	for key, current := range incoming {
		previous, exists := s.Entities[key]
		if exists {
			current = preserveIncomplete(previous, current)
		}
		if s.Baseline {
			if exists {
				s.diff(previous, current, now)
			}
		}
		s.Entities[key] = current
	}
	s.Tabs[tab] = membership
	s.Partial[tab] = partial
	s.Total[tab] = total
	s.LastSuccess = now
	s.trim()
}

func (s *State) Prune() {
	listed := make(map[domain.PRKey]bool)
	for _, keys := range s.Tabs {
		for _, key := range keys {
			listed[key] = true
		}
	}
	for _, dismissed := range s.DismissedIn {
		for key := range dismissed {
			listed[key] = true
		}
	}
	for key := range s.Entities {
		if !listed[key] {
			delete(s.Entities, key)
		}
	}
	for key := range s.Descriptions {
		if !listed[key] {
			delete(s.Descriptions, key)
		}
	}
}

func (s *State) Dismiss(tab domain.Tab, key domain.PRKey) {
	if s.DismissedIn[tab] == nil {
		s.DismissedIn[tab] = make(map[domain.PRKey]bool)
	}
	s.DismissedIn[tab][key] = true
}

func (s *State) Undismiss(tab domain.Tab, key domain.PRKey) {
	delete(s.DismissedIn[tab], key)
}

func (s *State) MigrateDismissed() {
	for key := range s.Dismissed {
		for tab, keys := range s.Tabs {
			if slices.Contains(keys, key) {
				s.Dismiss(domain.Tab(tab), key)
			}
		}
	}
	s.Dismissed = nil
}

func (s *State) Remember(items []domain.PullRequest) {
	if s.Entities == nil {
		s.Entities = make(map[domain.PRKey]domain.PullRequest)
	}
	for _, pr := range items {
		s.Entities[pr.Key] = pr
	}
}

func (s *State) restoreOnMention(key domain.PRKey, body string) {
	if s.Account.Login == "" {
		return
	}
	pattern := `(?i)(^|[^\w-])@` + regexp.QuoteMeta(s.Account.Login) + `($|[^\w-])`
	if regexp.MustCompile(pattern).MatchString(body) {
		for tab := range s.DismissedIn {
			delete(s.DismissedIn[tab], key)
		}
	}
}

func preserveIncomplete(previous, current domain.PullRequest) domain.PullRequest {
	if current.ClosedBy == "" && current.State == previous.State {
		current.ClosedBy = previous.ClosedBy
	}
	if !current.Checks.Available && len(current.CheckSnapshots) == 0 {
		current.Checks = previous.Checks
		current.CheckSnapshots = previous.CheckSnapshots
	}
	if !current.CommentsComplete && len(current.CommentSnapshots) == 0 {
		current.CommentSnapshots = previous.CommentSnapshots
	}
	if !current.ReviewsComplete && len(current.ReviewSnapshots) == 0 {
		current.ReviewSnapshots = previous.ReviewSnapshots
	}
	return current
}

func (s *State) MergeDetails(items []domain.PullRequest, now time.Time) {
	for _, current := range items {
		previous, exists := s.Entities[current.Key]
		if !exists {
			continue
		}
		if s.Baseline {
			if previous.CommentsComplete || len(previous.CommentSnapshots) > 0 {
				s.diffComments(previous, current, now)
			}
			if previous.ReviewsComplete || len(previous.ReviewSnapshots) > 0 {
				s.diffReviews(previous, current, now)
			}
			if previous.Checks.Available || len(previous.CheckSnapshots) > 0 {
				s.diffChecks(previous, current, now)
			}
		}
		s.Entities[current.Key] = current
	}
}

func (s *State) detectReviewChanges(membership []domain.PRKey, incoming map[domain.PRKey]domain.PullRequest, now time.Time) {
	oldReview := keySet(s.Tabs[domain.TabReview])
	newReview := keySet(membership)
	for key := range newReview {
		if !oldReview[key] {
			if _, existed := s.Entities[key]; existed && incoming[key].State == domain.StateOpen {
				pr := incoming[key]
				s.emit(pr, domain.ActivityRequest, key.NodeID, "", "Review requested", pr.URL, nil, now)
			}
		}
	}
	for key := range oldReview {
		if pr := s.Entities[key]; !newReview[key] && pr.State == domain.StateOpen {
			s.emit(pr, domain.ActivityRequest, key.NodeID, "", "Review request no longer current", pr.URL, nil, now)
		}
	}
}

func (s *State) retainMentionHistory(membership *[]domain.PRKey, incoming map[domain.PRKey]domain.PullRequest, now time.Time) {
	current := keySet(*membership)
	for _, oldKey := range s.Tabs[domain.TabMentions] {
		if current[oldKey] {
			continue
		}
		old, exists := s.Entities[oldKey]
		if !exists || now.Sub(old.UpdatedAt) > 30*24*time.Hour {
			continue
		}
		if _, retained := incoming[oldKey]; !retained {
			incoming[oldKey] = old
		}
		*membership = append(*membership, oldKey)
	}
}

func keySet(keys []domain.PRKey) map[domain.PRKey]bool {
	result := make(map[domain.PRKey]bool, len(keys))
	for _, key := range keys {
		result[key] = true
	}
	return result
}

func (s *State) diff(old, current domain.PullRequest, now time.Time) {
	commentChanged := s.diffComments(old, current, now)
	reviewChanged := s.diffReviews(old, current, now)
	s.diffChecks(old, current, now)
	if !commentChanged && old.ConversationComments != current.ConversationComments {
		s.emit(current, domain.ActivityComment, "", "", fmt.Sprintf("Comments %d → %d", old.ConversationComments, current.ConversationComments), current.URL, nil, now)
	}
	if !reviewChanged && old.ReviewDecision != current.ReviewDecision {
		s.emit(current, domain.ActivityReview, "", "", fmt.Sprintf("Review %s → %s", label(old.ReviewDecision), label(current.ReviewDecision)), current.URL, nil, now)
	}
	if old.State != current.State {
		s.emit(current, domain.ActivityLifecycle, "", "", fmt.Sprintf("%s → %s", old.State, current.State), current.URL, lifecycleTime(current), now)
	}
	if old.HeadOID != "" && old.HeadOID != current.HeadOID {
		s.emit(current, domain.ActivityHeadCommit, current.HeadOID, "", "New head commit", current.URL, nil, now)
	}
}

func (s *State) diffComments(old, current domain.PullRequest, now time.Time) bool {
	previous := make(map[string]domain.CommentSnapshot, len(old.CommentSnapshots))
	for _, snapshot := range old.CommentSnapshots {
		previous[snapshot.ID] = snapshot
	}
	changed := false
	for _, snapshot := range current.CommentSnapshots {
		before, exists := previous[snapshot.ID]
		if !exists || snapshot.UpdatedAt.After(before.UpdatedAt) {
			s.restoreOnMention(current.Key, snapshot.Body)
		}
		if !exists {
			summary := "New comment"
			if snapshot.Actor != "" {
				summary += " by @" + snapshot.Actor
			}
			occurred := snapshot.UpdatedAt
			s.emit(current, domain.ActivityComment, snapshot.ID, snapshot.Actor, summary, snapshot.URL, &occurred, now)
			changed = true
		} else if snapshot.UpdatedAt.After(before.UpdatedAt) {
			occurred := snapshot.UpdatedAt
			s.emit(current, domain.ActivityComment, snapshot.ID, snapshot.Actor, "Comment edited by @"+snapshot.Actor, snapshot.URL, &occurred, now)
			changed = true
		}
	}
	return changed
}

func (s *State) diffReviews(old, current domain.PullRequest, now time.Time) bool {
	previous := make(map[string]domain.ReviewSnapshot, len(old.ReviewSnapshots))
	for _, snapshot := range old.ReviewSnapshots {
		previous[snapshot.ID] = snapshot
	}
	changed := false
	for _, snapshot := range current.ReviewSnapshots {
		before, exists := previous[snapshot.ID]
		if !exists || before.State != snapshot.State {
			s.restoreOnMention(current.Key, snapshot.Body)
			summary := fmt.Sprintf("Review %s by @%s", snapshot.State, snapshot.Actor)
			occurred := snapshot.SubmittedAt
			s.emit(current, domain.ActivityReview, snapshot.ID, snapshot.Actor, summary, snapshot.URL, &occurred, now)
			changed = true
		}
	}
	return changed
}

func (s *State) diffChecks(old, current domain.PullRequest, now time.Time) {
	previous := make(map[string]domain.CheckSnapshot, len(old.CheckSnapshots))
	for _, snapshot := range old.CheckSnapshots {
		previous[snapshot.ID+"@"+snapshot.HeadOID] = snapshot
	}
	failed := false
	for _, snapshot := range current.CheckSnapshots {
		before, exists := previous[snapshot.ID+"@"+snapshot.HeadOID]
		if domain.CheckFailed(snapshot.Conclusion) && (!exists || before.Conclusion != snapshot.Conclusion) {
			s.emit(current, domain.ActivityCheck, snapshot.ID, "", fmt.Sprintf("%s: %s", snapshot.Name, snapshot.Conclusion), snapshot.URL, nil, now)
			failed = true
		}
	}
	if !old.Checks.Available || !current.Checks.Available {
		return
	}
	if old.Checks.Failed == 0 && current.Checks.Failed > 0 && !failed {
		s.emit(current, domain.ActivityCheck, "", "", "Checks failing: "+checks(current.Checks), current.URL, nil, now)
	}
	if old.Checks.Failed > 0 && current.Checks.Failed == 0 && current.Checks.Pending == 0 {
		s.emit(current, domain.ActivityCheck, "", "", "Checks passing again", current.URL, nil, now)
	}
}

func (s *State) emit(pr domain.PullRequest, kind domain.ActivityKind, subject, actor, summary, url string, occurred *time.Time, now time.Time) {
	s.Transition++
	source := fmt.Sprintf("%s:%s:%s:%d:%s", pr.Key, kind, subject, s.Transition, summary)
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(source)))[:20]
	if url == "" {
		url = pr.URL
	}
	s.Activities = append([]domain.Activity{{
		ID: id, PR: pr.Key, Kind: kind, SubjectID: subject, Actor: actor,
		Summary: summary, URL: url, OccurredAt: occurred, DetectedAt: now, Read: false,
	}}, s.Activities...)
}

func (s *State) Acknowledge(id string) {
	for index := range s.Activities {
		if s.Activities[index].ID == id {
			s.Activities[index].Read = true
			return
		}
	}
}

func (s *State) AcknowledgePR(key domain.PRKey) {
	for index := range s.Activities {
		if s.Activities[index].PR == key {
			s.Activities[index].Read = true
		}
	}
}

func (s *State) TogglePR(key domain.PRKey) {
	hasUnread := false
	for _, event := range s.Activities {
		if event.PR == key && event.Kind != domain.ActivityNewPR && !event.Read {
			hasUnread = true
			break
		}
	}
	if hasUnread {
		s.AcknowledgePR(key)
		return
	}
	latest := -1
	for index, event := range s.Activities {
		if event.PR == key && event.Kind != domain.ActivityNewPR &&
			(latest == -1 || event.DetectedAt.After(s.Activities[latest].DetectedAt)) {
			latest = index
		}
	}
	if latest >= 0 {
		s.Activities[latest].Read = false
	}
}

func (s *State) AcknowledgeAll() {
	for index := range s.Activities {
		s.Activities[index].Read = true
	}
}

func (s State) UnreadEvents() int {
	count := 0
	for _, event := range s.Activities {
		if !event.Read {
			count++
		}
	}
	return count
}

func (s State) UnreadPRs(tab domain.Tab) int {
	keys := make(map[domain.PRKey]bool)
	for _, key := range s.Tabs[tab] {
		keys[key] = true
	}
	unread := make(map[domain.PRKey]bool)
	for _, event := range s.Activities {
		if !event.Read && keys[event.PR] {
			unread[event.PR] = true
		}
	}
	return len(unread)
}

func (s *State) trim() {
	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	kept := s.Activities[:0]
	acknowledged := 0
	for _, event := range s.Activities {
		if event.Read && (event.DetectedAt.Before(cutoff) || acknowledged >= 1000) {
			continue
		}
		if event.Read {
			acknowledged++
		}
		kept = append(kept, event)
	}
	s.Activities = kept
}

func label(value domain.ReviewDecision) string {
	if value == "" {
		return "none"
	}
	return string(value)
}

func checks(value domain.CheckSummary) string {
	if !value.Available {
		return "unavailable"
	}
	return fmt.Sprintf("%d passed, %d failed, %d pending", value.Passed, value.Failed, value.Pending)
}

func lifecycleTime(pr domain.PullRequest) *time.Time {
	if pr.State == domain.StateMerged {
		return pr.MergedAt
	}
	if pr.State == domain.StateClosed {
		return pr.ClosedAt
	}
	return nil
}

func (s *State) SetDescriptions(bodies map[domain.PRKey]string) {
	if s.Descriptions == nil {
		s.Descriptions = make(map[domain.PRKey]string)
	}
	maps.Copy(s.Descriptions, bodies)
}
