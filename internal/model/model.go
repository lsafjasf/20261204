package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// SourceStatus is the freshness state of an external knowledge source.
type SourceStatus string

const (
	StatusFresh       SourceStatus = "fresh"
	StatusStale       SourceStatus = "stale"
	StatusSyncing     SourceStatus = "syncing"
	StatusFailed      SourceStatus = "failed"
	StatusNeverSynced SourceStatus = "never_synced"
)

// ChangeType is how a remote document differs from the local index.
type ChangeType string

const (
	ChangeAdded   ChangeType = "added"
	ChangeUpdated ChangeType = "updated"
	ChangeDeleted ChangeType = "deleted"
)

// IncrementStatus tracks the backfill lifecycle of one changed document.
type IncrementStatus string

const (
	IncrementPending IncrementStatus = "pending"
	IncrementApplied IncrementStatus = "applied"
	IncrementSkipped IncrementStatus = "skipped"
)

// Duration wraps time.Duration so it can be marshaled as a human-readable
// string such as "5m" while staying usable inside JSON persistence.
type Duration struct {
	time.Duration
}

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.Duration.String())
}

func (d *Duration) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(text)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", text, err)
	}
	d.Duration = parsed
	return nil
}

// Source is a registered external knowledge source.
type Source struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	SyncInterval   Duration     `json:"sync_interval"`
	StaleThreshold Duration     `json:"stale_threshold"`
	LastSuccessAt  *time.Time   `json:"last_success_at,omitempty"`
	LastTaskID     int64        `json:"last_task_id,omitempty"`
	Status         SourceStatus `json:"status"`
	StaleReason    string       `json:"stale_reason,omitempty"`
	RunningTaskID  int64        `json:"running_task_id,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
}

// IsStale reports whether the source has crossed its delay threshold.
// A source without a successful sync is considered stale once its age
// relative to creation time exceeds the threshold.
func (s *Source) IsStale(now time.Time) bool {
	base := s.CreatedAt
	if s.LastSuccessAt != nil {
		base = *s.LastSuccessAt
	}
	return now.Sub(base) >= s.StaleThreshold.Duration
}

// Delay returns how long ago the last successful sync completed.
func (s *Source) Delay(now time.Time) time.Duration {
	if s.LastSuccessAt == nil {
		return now.Sub(s.CreatedAt)
	}
	return now.Sub(*s.LastSuccessAt)
}

// Document is one indexed knowledge document.
type Document struct {
	ID        string    `json:"id"`
	SourceID  string    `json:"source_id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Hash      string    `json:"hash"`
	UpdatedAt time.Time `json:"updated_at"`
	IndexedAt time.Time `json:"indexed_at"`
}

// HashContent returns the stable hash used to detect content changes.
func HashContent(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// DocChange is one entry of the diff produced by the local mock.
type DocChange struct {
	Doc     Document   `json:"doc"`
	Change  ChangeType `json:"change"`
	OldHash string     `json:"old_hash,omitempty"`
}

// DiffResult is the full mock comparison for one sync run.
type DiffResult struct {
	SourceID string      `json:"source_id"`
	Changes  []DocChange `json:"changes"`
	At       time.Time   `json:"at"`
}

// Suggestion is a locally generated backfill recommendation.
type Suggestion struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

// SyncTask is one scheduled or manually triggered synchronization task.
type SyncTask struct {
	ID          int64      `json:"id"`
	SourceID    string     `json:"source_id"`
	Trigger     string     `json:"trigger"` // manual or scheduled
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	Success     bool       `json:"success"`
	Message     string     `json:"message,omitempty"`
	ChangeCount int        `json:"change_count,omitempty"`
	Applied     int        `json:"applied,omitempty"`
}

// AffectedDoc records a document impacted by sync delay or failure.
type AffectedDoc struct {
	ID          int64        `json:"id"`
	SourceID    string       `json:"source_id"`
	DocID       string       `json:"doc_id"`
	Title       string       `json:"title"`
	Change      ChangeType   `json:"change"`
	DetectedAt  time.Time    `json:"detected_at"`
	TaskID      int64        `json:"task_id"`
	ResolvedAt  *time.Time   `json:"resolved_at,omitempty"`
	Suggestions []Suggestion `json:"suggestions"`
}

// IncrementalTask is the persisted backfill work item for one change.
type IncrementalTask struct {
	ID         int64           `json:"id"`
	SourceID   string          `json:"source_id"`
	DocID      string          `json:"doc_id"`
	Title      string          `json:"title"`
	Change     ChangeType      `json:"change"`
	Status     IncrementStatus `json:"status"`
	CreatedAt  time.Time       `json:"created_at"`
	AppliedAt  *time.Time      `json:"applied_at,omitempty"`
	TaskID     int64           `json:"task_id"`
	Suggestion Suggestion      `json:"suggestion"`
}

// State is the root object persisted to state.json.
type State struct {
	NextTaskID      int64              `json:"next_task_id"`
	NextAffectedID  int64              `json:"next_affected_id"`
	NextIncrementID int64              `json:"next_increment_id"`
	Sources         []*Source          `json:"sources"`
	Documents       []*Document        `json:"documents"`
	Tasks           []*SyncTask        `json:"tasks"`
	Affected        []*AffectedDoc     `json:"affected_docs"`
	Incremental     []*IncrementalTask `json:"incremental_tasks"`
}

// FreshnessView is the payload of the freshness page/API.
type FreshnessView struct {
	GeneratedAt     time.Time         `json:"generated_at"`
	StaleThresholds map[string]string `json:"stale_thresholds"`
	Sources         []*Source         `json:"sources"`
	OpenAffected    int               `json:"open_affected_docs"`
	OpenIncremental int               `json:"open_incremental_tasks"`
}
