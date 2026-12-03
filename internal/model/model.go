package model

import "time"

const (
	DocumentActive   = "active"
	DocumentDeleted  = "deleted"
	DocumentReplaced = "replaced"

	ClaimValid         = "valid"
	ClaimSourceInvalid = "source_invalid"

	AnswerPublished = "published"
	AnswerDraft     = "draft"

	CleanupRunning   = "running"
	CleanupCompleted = "completed"
	CleanupRestoring = "restoring"
	CleanupRestored  = "restored"
)

type Document struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Status          string    `json:"status"`
	Version         int       `json:"version"`
	PreviousVersion int       `json:"previous_version,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Chunk struct {
	ID         string `json:"id"`
	DocumentID string `json:"document_id"`
	Version    int    `json:"version"`
	Ordinal    int    `json:"ordinal"`
	Text       string `json:"text"`
	Retired    bool   `json:"retired"`
}

type CitationSnapshot struct {
	ID              string    `json:"id"`
	AnswerID        string    `json:"answer_id"`
	ChunkID         string    `json:"chunk_id"`
	DocumentID      string    `json:"document_id"`
	DocumentVersion int       `json:"document_version"`
	Quote           string    `json:"quote"`
	CapturedAt      time.Time `json:"captured_at"`
	Invalid         bool      `json:"invalid"`
	InvalidReason   string    `json:"invalid_reason,omitempty"`
}

type Claim struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	CitationIDs []string `json:"citation_ids"`
	Status      string   `json:"status"`
	Reason      string   `json:"reason,omitempty"`
}

type Answer struct {
	ID              string     `json:"id"`
	Question        string     `json:"question"`
	Conclusion      string     `json:"conclusion"`
	Status          string     `json:"status"`
	Published       bool       `json:"published"`
	SourceInvalid   bool       `json:"source_invalid"`
	InvalidReason   string     `json:"invalid_reason,omitempty"`
	InvalidatedAt   *time.Time `json:"invalidated_at,omitempty"`
	RegeneratePath  string     `json:"regenerate_path"`
	Claims          []Claim    `json:"claims"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	RegeneratedFrom string     `json:"regenerated_from,omitempty"`
}

type CacheEntry struct {
	ID            string    `json:"id"`
	Key           string    `json:"key"`
	DocumentID    string    `json:"document_id"`
	ChunkID       string    `json:"chunk_id"`
	SourceVersion int       `json:"source_version"`
	Stale         bool      `json:"stale"`
	StaleReason   string    `json:"stale_reason,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type RunningQuery struct {
	ID          string    `json:"id"`
	Text        string    `json:"text"`
	CacheKeys   []string  `json:"cache_keys"`
	CitationIDs []string  `json:"citation_ids"`
	DocumentIDs []string  `json:"document_ids"`
	StartedAt   time.Time `json:"started_at"`
}

type CleanupBatch struct {
	Index       int       `json:"index"`
	Action      string    `json:"action"`
	EntryIDs    []string  `json:"entry_ids"`
	CompletedAt time.Time `json:"completed_at"`
}

type CleanupJob struct {
	ID                string         `json:"id"`
	Status            string         `json:"status"`
	BatchSize         int            `json:"batch_size"`
	Entries           []CacheEntry   `json:"entries"`
	RemovedIDs        []string       `json:"removed_ids"`
	RestoredIDs       []string       `json:"restored_ids"`
	ProtectedKeys     []string       `json:"protected_keys,omitempty"`
	ProtectedQueryIDs []string       `json:"protected_query_ids,omitempty"`
	Batches           []CleanupBatch `json:"batches"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
}

type State struct {
	Documents      []Document         `json:"documents"`
	Chunks         []Chunk            `json:"chunks"`
	Citations      []CitationSnapshot `json:"citations"`
	Answers        []Answer           `json:"answers"`
	Caches         []CacheEntry       `json:"caches"`
	RunningQueries []RunningQuery     `json:"running_queries"`
	CleanupJobs    []CleanupJob       `json:"cleanup_jobs"`
}
