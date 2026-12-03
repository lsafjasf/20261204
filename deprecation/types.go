package main

import "time"

// VersionConfig describes one registered model or API version.
type VersionConfig struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"` // "model" or "api"
	Name          string    `json:"name"`
	Version       string    `json:"version"`
	Status        string    `json:"status"` // active, migrating, deprecated
	ReplacementID string    `json:"replacementId,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

// Dependency is anything that references a version and must be
// migrated before that version can be deprecated.
type Dependency struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // prompt, schema, tool, caller
	Name      string `json:"name"`
	VersionID string `json:"versionId"`
	Detail    string `json:"detail"`
	Migrated  bool   `json:"migrated"`
}

// PlanItem is the migration action for a single dependency.
type PlanItem struct {
	DependencyID string `json:"dependencyId"`
	Type         string `json:"type"`
	Name         string `json:"name"`
	Compatible   bool   `json:"compatible"`
	MockResponse string `json:"mockResponse"`
	Action       string `json:"action"` // auto-migrate, manual-review, incompatible
}

// MigrationPlan pairs a source/target version with simulated results.
type MigrationPlan struct {
	ID          string     `json:"id"`
	FromVersion string     `json:"fromVersion"`
	ToVersion   string     `json:"toVersion"`
	Items       []PlanItem `json:"items"`
	Simulated   bool       `json:"simulated"`
	Passed      bool       `json:"passed"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// IsolationRecord captures one request pinned to a config snapshot.
type IsolationRecord struct {
	ID         string    `json:"id"`
	RequestID  string    `json:"requestId"`
	Model      string    `json:"model"`
	VersionID  string    `json:"versionId"`
	Prompt     string    `json:"prompt"`
	Outcome    string    `json:"outcome"` // pending, success, failed, rolled_back
	Response   string    `json:"response,omitempty"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
}

// RollbackRecord is written whenever a request or migration rolls back.
type RollbackRecord struct {
	ID               string    `json:"id"`
	RequestID        string    `json:"requestId"`
	Model            string    `json:"model"`
	FromVersionID    string    `json:"fromVersionId"`
	ToVersionID      string    `json:"toVersionId"` // the old config restored
	Reason           string    `json:"reason"`
	PreservedRequest string    `json:"preservedRequest"` // unfinished request payload
	At               time.Time `json:"at"`
}
