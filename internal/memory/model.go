// Package memory implements long-term memory export, legacy v1 -> v2
// migration, re-import, conflict review and rollback. It depends only on
// the Go 1.24 standard library.
package memory

// Scope identifies the visibility boundary of a memory.
type Scope struct {
	Type string `json:"type"` // session | user | global
	ID   string `json:"id"`
}

// SourceRef is a pointer back to the evidence that produced a memory.
type SourceRef struct {
	Kind     string `json:"kind"`               // chat_message | note | document
	Ref      string `json:"ref"`                // stable id inside the mock source
	URL      string `json:"url,omitempty"`      // local mock URL
	Label    string `json:"label,omitempty"`    // human readable origin label
	Snapshot string `json:"snapshot,omitempty"` // legacy snapshot id the ref belongs to
}

// Memory is the v2 long-term memory record.
type Memory struct {
	ID            string      `json:"id"`
	Content       string      `json:"content"`
	Scope         Scope       `json:"scope"`
	ValidFrom     string      `json:"valid_from"`
	ValidUntil    string      `json:"valid_until,omitempty"`
	Sources       []SourceRef `json:"sources"`
	Tags          []string    `json:"tags"`
	SchemaVersion int         `json:"schema_version"`
	Status        string      `json:"status"` // active | archived | cleared
	Origin        string      `json:"origin"` // legacy-migration | import | manual
	CreatedAt     string      `json:"created_at"`
	UpdatedAt     string      `json:"updated_at"`
	Revision      int         `json:"revision"`
}

// Tombstone records a user-cleared memory so that imports and migrations
// can never resurrect its content.
type Tombstone struct {
	MemoryID  string `json:"memory_id"`
	DeletedAt string `json:"deleted_at"`
	Reason    string `json:"reason"`
	Source    string `json:"source,omitempty"`
}

// State is the persisted memory store (state.json).
type State struct {
	Memories   []Memory    `json:"memories"`
	Tombstones []Tombstone `json:"tombstones"`
	UpdatedAt  string      `json:"updated_at"`
}

// ExportPackage is the portable long-term memory bundle.
type ExportPackage struct {
	Format         string      `json:"format"`
	PackageVersion int         `json:"package_version"`
	SchemaVersion  int         `json:"schema_version"`
	ExportID       string      `json:"export_id"`
	ExportedAt     string      `json:"exported_at"`
	Exporter       string      `json:"exporter"`
	Memories       []Memory    `json:"memories"`
	Tombstones     []Tombstone `json:"tombstones"`
	Checksum       string      `json:"checksum"`
}

// LegacySnapshot is the local-mock dump of old session memories (v1).
type LegacySnapshot struct {
	Format     string          `json:"format"`
	SnapshotID string          `json:"snapshotId"`
	Version    string          `json:"version"`
	Source     string          `json:"source"`
	TakenAt    string          `json:"takenAt"`
	Sessions   []LegacySession `json:"sessions"`
	Memories   []LegacyMemory  `json:"memories"`
}

// LegacySession describes an old chat session in the mock.
type LegacySession struct {
	SessionID string `json:"sessionId"`
	UserID    string `json:"userId"`
	Title     string `json:"title"`
	StartedAt string `json:"startedAt"`
}

// LegacySource is the v1 source reference shape.
type LegacySource struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
	URL  string `json:"url"`
}

// LegacyMemory is a single v1 memory sample.
type LegacyMemory struct {
	MemoryID   string       `json:"memoryId"`
	SessionID  string       `json:"sessionId"`
	UserID     string       `json:"userId"`
	Audience   string       `json:"audience"` // session | user | global
	Text       string       `json:"text"`
	CreatedAt  string       `json:"createdAt"`
	ExpiresAt  string       `json:"expiresAt,omitempty"`
	Source     LegacySource `json:"source"`
	Confidence float64      `json:"confidence"`
}

// Conflict is one diverging field between current v2 state and the
// candidate mapped from the frozen legacy snapshot.
type Conflict struct {
	ID              string `json:"id"`
	RunID           string `json:"run_id"`
	MemoryID        string `json:"memory_id"`
	LegacyID        string `json:"legacy_id"`
	SessionID       string `json:"session_id"`
	Field           string `json:"field"`
	FieldLabel      string `json:"field_label"`
	CurrentValue    any    `json:"current_value"`
	CandidateValue  any    `json:"candidate_value"`
	CandidateMemory Memory `json:"candidate_memory"`
	Status          string `json:"status"` // pending | resolved_current | resolved_candidate | resolved_custom
	Decision        string `json:"decision,omitempty"`
	Note            string `json:"note,omitempty"`
	CreatedAt       string `json:"created_at"`
	ResolvedAt      string `json:"resolved_at,omitempty"`
}

// SkippedDeleted explains why a legacy record was not migrated.
type SkippedDeleted struct {
	MemoryID    string `json:"memory_id"`
	LegacyID    string `json:"legacy_id"`
	SessionID   string `json:"session_id"`
	Reason      string `json:"reason"`
	TombstoneAt string `json:"tombstone_at"`
}

// RollbackInfo records the outcome of a rollback action on a run.
type RollbackInfo struct {
	At                 string `json:"at"`
	RestoredMemories   int    `json:"restored_memories"`
	RestoredTombstones int    `json:"restored_tombstones"`
	SnapshotFile       string `json:"snapshot_file"`
}

// MigrationRun is the archived record of one v1 -> v2 migration attempt.
type MigrationRun struct {
	Format               string           `json:"format"`
	ID                   string           `json:"id"`
	Version              string           `json:"version"`
	ArchiveVersion       string           `json:"archive_version"`
	FromSchema           int              `json:"from_schema"`
	ToSchema             int              `json:"to_schema"`
	SnapshotID           string           `json:"snapshot_id"`
	SnapshotFile         string           `json:"snapshot_file"`
	StartedAt            string           `json:"started_at"`
	FinishedAt           string           `json:"finished_at,omitempty"`
	Status               string           `json:"status"` // completed | rolled_back
	TotalLegacy          int              `json:"total_legacy"`
	Inserted             int              `json:"inserted"`
	Unchanged            int              `json:"unchanged"`
	ConflictFieldCount   int              `json:"conflict_field_count"`
	SkippedDeleted       []SkippedDeleted `json:"skipped_deleted"`
	Conflicts            []Conflict       `json:"conflicts"`
	ConflictArchiveFile  string           `json:"conflict_archive_file"`
	RollbackSnapshotFile string           `json:"rollback_snapshot_file"`
	Rollback             *RollbackInfo    `json:"rollback,omitempty"`
}

// ConflictArchive is the versioned JSON archive of conflict fields.
type ConflictArchive struct {
	Format      string     `json:"format"`
	Version     string     `json:"version"`
	Migration   string     `json:"migration"`
	RunID       string     `json:"run_id"`
	SnapshotID  string     `json:"snapshot_id"`
	GeneratedAt string     `json:"generated_at"`
	Conflicts   []Conflict `json:"conflicts"`
}

// RollbackSnapshot is the pre-migration state backup used for rollback.
type RollbackSnapshot struct {
	Format     string   `json:"format"`
	Version    string   `json:"version"`
	Migration  string   `json:"migration"`
	RunID      string   `json:"run_id"`
	CreatedAt  string   `json:"created_at"`
	Reason     string   `json:"reason"`
	AppliedIDs []string `json:"applied_ids"`
	State      State    `json:"state"`
}

// ImportReport summarizes an import attempt.
type ImportReport struct {
	Format           string           `json:"format"`
	ImportID         string           `json:"import_id"`
	PackageID        string           `json:"package_id"`
	ImportedAt       string           `json:"imported_at"`
	Added            int              `json:"added"`
	Updated          int              `json:"updated"`
	Unchanged        int              `json:"unchanged"`
	SkippedDeleted   []SkippedDeleted `json:"skipped_deleted"`
	Invalid          []ImportInvalid  `json:"invalid"`
	TombstonesMerged int              `json:"tombstones_merged"`
	ChecksumOK       bool             `json:"checksum_ok"`
	ArchiveFile      string           `json:"archive_file,omitempty"`
}

// ImportInvalid describes a rejected package record.
type ImportInvalid struct {
	MemoryID string `json:"memory_id"`
	Reason   string `json:"reason"`
}

// ArchiveFile is a file entry returned by the archive listing API.
type ArchiveFile struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Version string `json:"version,omitempty"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}
