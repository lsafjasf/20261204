package model

import "time"

// SubStatus is the lifecycle state of a single sub-question node.
type SubStatus string

const (
	StatusPending  SubStatus = "pending"  // not executed yet
	StatusReady    SubStatus = "ready"    // dependencies satisfied, runnable
	StatusRunning  SubStatus = "running"  // a retrieval hop is in flight
	StatusDone     SubStatus = "done"     // evidence collected and merged
	StatusBlocked  SubStatus = "blocked"  // prerequisite evidence missing; next hop stopped
	StatusStale    SubStatus = "stale"    // upstream changed; result must be recomputed
	StatusCanceled SubStatus = "canceled" // result explicitly undone by the user
)

// SubQuestion is a node in the dependency DAG.
type SubQuestion struct {
	ID           string   `json:"id"`
	Text         string   `json:"text"`
	Dependencies []string `json:"dependencies"`
	Query        string   `json:"query"`
	// Fingerprint is the de-duplication key. Questions with the same
	// fingerprint (and identical dependency set) reuse one result.
	Fingerprint string    `json:"fingerprint"`
	Status      SubStatus `json:"status"`
	// GapReason is set when a prerequisite could not provide evidence.
	GapReason string    `json:"gapReason,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// EvidenceItem is one candidate returned by the local mock.
type EvidenceItem struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Title  string `json:"title"`
	Score  int    `json:"score"`
}

// Page describes the pagination window of a retrieval hop.
type Page struct {
	Cursor     string `json:"cursor"`
	NextCursor string `json:"nextCursor,omitempty"`
	PageNo     int    `json:"pageNo"`
	PageSize   int    `json:"pageSize"`
	HasMore    bool   `json:"hasMore"`
}

// Hop is one retrieval round for one sub-question. Every hop is archived.
type Hop struct {
	HopNo     int            `json:"hopNo"`
	SubID     string         `json:"subId"`
	Query     string         `json:"query"`
	Page      Page           `json:"page"`
	Items     []EvidenceItem `json:"items"`
	Timestamp time.Time      `json:"timestamp"`
	// Missing is true when the mock returned no candidates (a gap).
	Missing bool `json:"missing,omitempty"`
}

// Result is the accumulated, evidence-merged output of a sub-question.
type Result struct {
	SubID   string         `json:"subId"`
	Summary string         `json:"summary"`
	Items   []EvidenceItem `json:"items"`
	Updated time.Time      `json:"updated"`
}

// UndoRecord archives a single user-level undo of a sub-question result.
type UndoRecord struct {
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	SubID     string    `json:"subId"`
	Reason    string    `json:"reason"`
	Previous  Result    `json:"previous"`
}

// Run is the full state of one complex-question investigation.
type Run struct {
	ID       string                  `json:"id"`
	Question string                  `json:"question"`
	Subs     map[string]*SubQuestion `json:"subs"`
	Hops     []Hop                   `json:"hops"`
	Results  map[string]*Result      `json:"results"`
	Undos    []UndoRecord            `json:"undos"`
	// Gaps lists sub-question IDs whose next hop stopped for missing evidence.
	Gaps      []string  `json:"gaps"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
