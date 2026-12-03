package sessionmigrate

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
	"time"
)

// DemoManualRollbackReason is the exact reason used by the manual rollback
// drill, which exercises the same path as the recovery page and HTTP API.
const DemoManualRollbackReason = "demo: 人工回退演练（与恢复页/API 同一回退路径）"

// Service runs migrations and rollbacks against a JSON file store.
type Service struct {
	Store *Store
	Judge *MockCompatJudge

	mu  sync.Mutex
	now func() time.Time
}

// NewService wires a service with the deterministic mock judge.
func NewService(store *Store) *Service {
	return &Service{Store: store, Judge: NewMockCompatJudge(), now: time.Now}
}

func (s *Service) timestamp() string { return s.now().Format(time.RFC3339Nano) }

func randomHex4() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newMigrationID(now time.Time) string {
	return "mig-" + now.UTC().Format("20060102T150405") + "-" + randomHex4()
}

func newRollbackID(now time.Time) string {
	return "rb-" + now.UTC().Format("20060102T150405") + "-" + randomHex4()
}

// Toolchain reports the Go runtime version used to build/run the service.
func Toolchain() string { return runtime.Version() }

// SeedDemo writes the canonical v1 demo fixtures into the session directory.
func (s *Service) SeedDemo() error {
	seeds, err := DemoSeeds()
	if err != nil {
		return err
	}
	for _, seed := range seeds {
		if err := s.Store.WriteBytesAtomic(seed.RelPath, seed.Raw, 0o644); err != nil {
			return fmt.Errorf("seed %s: %w", seed.ID, err)
		}
	}
	return nil
}

func (s *Service) upsertRollbackPoint(point RollbackPoint) error {
	points, err := s.Store.LoadRollbackPoints()
	if err != nil {
		return err
	}
	replaced := false
	for i := range points {
		if points[i].RollbackPointID == point.RollbackPointID {
			points[i] = point
			replaced = true
			break
		}
	}
	if !replaced {
		points = append(points, point)
	}
	return s.Store.SaveRollbackPoints(points)
}

// restoreSnapshot copies the snapshot bytes back over the live session file
// and verifies the SHA-256 matches the recorded snapshot checksum.
func (s *Service) restoreSnapshot(sessionRel, snapshotRel, expectedSHA string) error {
	data, err := s.Store.ReadBytes(snapshotRel)
	if err != nil {
		return fmt.Errorf("read snapshot: %w", err)
	}
	if got := sha256Hex(data); got != expectedSHA {
		return fmt.Errorf("snapshot checksum mismatch: got %s want %s", got[:12], expectedSHA[:12])
	}
	if err := s.Store.WriteBytesAtomic(sessionRel, data, 0o644); err != nil {
		return fmt.Errorf("restore session file: %w", err)
	}
	restored, err := s.Store.ReadBytes(sessionRel)
	if err != nil {
		return err
	}
	if got := sha256Hex(restored); got != expectedSHA {
		return fmt.Errorf("restored session checksum mismatch: got %s want %s", got[:12], expectedSHA[:12])
	}
	return nil
}

func firstBlockVerdict(verdicts []Verdict) *Verdict {
	for i := range verdicts {
		if verdicts[i].Decision == DecisionBlock {
			return &verdicts[i]
		}
	}
	return nil
}

// MigrateSession runs the full ordered pipeline for one session. Business
// outcomes (including compatibility blocks and automatic rollback) are
// returned as records with HTTP-OK semantics; only infrastructure errors
// are returned as Go errors.
func (s *Service) MigrateSession(sessionID, trigger string) (*Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sessionRel := "sessions/" + sessionID + ".json"
	raw, err := s.Store.ReadBytes(sessionRel)
	if err != nil {
		return nil, fmt.Errorf("read session %s: %w", sessionID, err)
	}
	var peek struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &peek); err != nil {
		return nil, fmt.Errorf("parse session %s: %w", sessionID, err)
	}
	if peek.SchemaVersion == SchemaV2 {
		now := s.now()
		return &Record{
			SessionID: sessionID, Trigger: trigger,
			StartedAt: ts(now), FinishedAt: ts(now),
			FromVersion: SchemaV2, ToVersion: SchemaV2,
			Status: StatusAlreadyMigrated,
			Stages: []Stage{{
				Name: "check", Status: StageOK, At: ts(now),
				Detail: "session already at " + SchemaV2 + "; no migration needed",
			}},
		}, nil
	}
	if peek.SchemaVersion != SchemaV1 {
		return nil, fmt.Errorf("unsupported schema version %q for %s", peek.SchemaVersion, sessionID)
	}

	var v1 V1Document
	if err := json.Unmarshal(raw, &v1); err != nil {
		return nil, fmt.Errorf("decode v1 session %s: %w", sessionID, err)
	}

	now := s.now()
	migrationID := newMigrationID(now)
	rollbackID := newRollbackID(now)
	rec := &Record{
		MigrationID: migrationID, SessionID: sessionID, Trigger: trigger,
		StartedAt: ts(now), FromVersion: SchemaV1, ToVersion: SchemaV2,
		Stages: []Stage{}, Findings: []Finding{}, Verdicts: []Verdict{},
		Counts: Counts{
			MessagesBefore: len(v1.Messages), Branches: len(v1.Branches),
			Summaries: len(v1.Summaries), ToolPlans: len(v1.ToolPlans),
		},
	}
	addStage := func(name, status, detail string) {
		rec.Stages = append(rec.Stages, Stage{Name: name, Status: status, At: s.timestamp(), Detail: detail})
	}

	// Stage 1: immutable old-structure snapshot + rollback point identity.
	snapshotRel := fmt.Sprintf("snapshots/%s/%s.snapshot.json", sessionID, migrationID)
	if err := s.Store.WriteBytesAtomic(snapshotRel, raw, 0o644); err != nil {
		return nil, err
	}
	snapshotSHA := sha256Hex(raw)
	rec.SnapshotFile = snapshotRel
	rec.SnapshotSHA256 = snapshotSHA
	rec.RollbackPointID = rollbackID
	addStage("snapshot", StageOK, fmt.Sprintf(
		"old structure snapshot saved (%d bytes, sha256 %s)", len(raw), snapshotSHA[:12]))

	// Stage 2: branch graph extraction and before fingerprint.
	graphBefore := BuildGraphV1(&v1)
	addStage("branches", StageOK, fmt.Sprintf(
		"branches=%d roots=%d parent_edges=%d merge_edges=%d fingerprint=%s",
		graphBefore.Nodes, len(graphBefore.Roots), graphBefore.ParentEdges,
		graphBefore.MergeEdges, graphBefore.FingerprintBefore[:12]))

	// Stage 3: messages with per-branch position.
	v2Messages := migrateMessages(v1.Messages)
	rec.Counts.MessagesAfter = len(v2Messages)
	addStage("messages", StageOK, fmt.Sprintf(
		"messages=%d migrated with per-branch position", len(v2Messages)))

	// Stage 4: summaries re-scoped to branches.
	v2Summaries := migrateSummaries(v1.Summaries)
	addStage("summaries", StageOK, fmt.Sprintf(
		"summaries=%d re-scoped to branches", len(v2Summaries)))

	// Stage 5: tool plans normalized to resumable v2 plans.
	v2Plans := migrateToolPlans(v1.ToolPlans, s.now())
	addStage("tool_plans", StageOK, fmt.Sprintf(
		"tool_plans=%d normalized to resumable v2 plans", len(v2Plans)))

	// Stage 6: unknown-field scan + deterministic mock compatibility verdict.
	inputFindings, err := scanInput(raw)
	if err != nil {
		return nil, err
	}
	allFindings, verdicts, compat := s.Judge.Analyze(inputFindings, graphBefore.MergeEdges > 0)
	rec.InputFindings = inputFindings
	rec.Findings = allFindings
	rec.Verdicts = verdicts
	rec.Compat = compat
	rec.Counts.UnknownFindings = len(inputFindings)
	rec.Counts.BlockedVerdicts = compat.ByDecision[DecisionBlock]

	if block := firstBlockVerdict(verdicts); block != nil {
		reason := BlockReason(*block)
		addStage("compatibility", StageError, reason)
		if err := s.restoreSnapshot(sessionRel, snapshotRel, snapshotSHA); err != nil {
			return nil, err
		}
		rec.Status = StatusRolledBack
		rec.FailStage = "compatibility"
		rec.FailReason = reason
		rec.FinishedAt = s.timestamp()
		rec.Rollback = &RollbackInfo{
			Performed: true, Manual: false, At: s.timestamp(),
			Reason:              "migration failure at compatibility: " + reason,
			RestoredSHA256:      snapshotSHA,
			RollbackPointStatus: RollbackRolledBack,
		}
		point := RollbackPoint{
			RollbackPointID: rollbackID, MigrationID: migrationID, SessionID: sessionID,
			CreatedAt: rec.StartedAt, SessionFile: sessionRel, SnapshotFile: snapshotRel,
			SnapshotSHA256: snapshotSHA, OriginalSchema: SchemaV1,
			Status: RollbackRolledBack,
			Reason: "migration failure at compatibility: " + reason,
		}
		if err := s.upsertRollbackPoint(point); err != nil {
			return nil, err
		}
		if err := s.Store.SaveRecord(rec); err != nil {
			return nil, err
		}
		return rec, nil
	}
	addStage("compatibility", StageOK, fmt.Sprintf(
		"findings=%d verdicts=%d decisions=%v legacy_compatible=%t judge=%s",
		compat.Total, len(verdicts), compat.ByDecision, compat.LegacyCompatible, s.Judge.Name()))

	// Stage 7: assemble v2 document and the strict v1 legacy projection.
	extensions := buildLegacyExtensions(raw, allFindings, verdicts)
	v2Doc := &V2Document{
		SchemaVersion: SchemaV2,
		Session: V2SessionMeta{
			SessionID: v1.SessionID, Title: v1.Title,
			CreatedAt: v1.CreatedAt, UpdatedAt: v1.UpdatedAt, MigratedAt: s.timestamp(),
		},
		Branches:         migrateBranches(v1.Branches),
		Messages:         v2Messages,
		Summaries:        v2Summaries,
		ToolPlans:        v2Plans,
		LegacyExtensions: extensions,
	}
	v2Bytes, err := marshalIndentJSON(v2Doc)
	if err != nil {
		return nil, err
	}
	legacyDoc := projectV1(v2Doc)
	legacyBytes, err := marshalIndentJSON(legacyDoc)
	if err != nil {
		return nil, err
	}
	if _, err := decodeStrictV1(legacyBytes); err != nil {
		return nil, fmt.Errorf("strict v1 legacy projection is not readable by old clients: %w", err)
	}
	legacyRel := "legacy/" + sessionID + ".v1.json"
	if err := s.Store.WriteBytesAtomic(sessionRel, v2Bytes, 0o644); err != nil {
		return nil, err
	}
	if err := s.Store.WriteBytesAtomic(legacyRel, legacyBytes, 0o644); err != nil {
		return nil, err
	}
	rec.Legacy = &LegacyInfo{
		File: legacyRel, StrictV1DecodeOK: true, Bytes: len(legacyBytes),
		DroppedForLegacy: compat.ByDecision[DecisionDropLegacy],
	}
	addStage("persist", StageOK, "v2 session and strict v1 legacy projection written atomically")

	// Graph after migration must match the before fingerprint.
	graphAfter := BuildGraphV2(v2Doc)
	preserved := graphBefore.FingerprintBefore == graphAfter.FingerprintBefore
	graphAfter.FingerprintBefore = graphBefore.FingerprintBefore
	graphAfter.Preserved = preserved
	rec.Graph = graphAfter

	rec.Status = StatusSucceeded
	rec.CurrentSchemaAfter = SchemaV2
	rec.FinishedAt = s.timestamp()
	point := RollbackPoint{
		RollbackPointID: rollbackID, MigrationID: migrationID, SessionID: sessionID,
		CreatedAt: rec.StartedAt, SessionFile: sessionRel, SnapshotFile: snapshotRel,
		SnapshotSHA256: snapshotSHA, OriginalSchema: SchemaV1,
		Status: RollbackRetained,
		Reason: "migration succeeded; rollback point retained for manual recovery",
	}
	if err := s.upsertRollbackPoint(point); err != nil {
		return nil, err
	}
	if err := s.Store.SaveRecord(rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// Rollback restores the snapshot of a previous migration through the same
// path used by the recovery page and the HTTP API.
func (s *Service) Rollback(migrationID, reason string) (*Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	recordRel := "migrations/" + migrationID + ".json"
	var rec Record
	if err := s.Store.ReadJSON(recordRel, &rec); err != nil {
		return nil, fmt.Errorf("migration record %s not found: %w", migrationID, err)
	}
	if rec.SnapshotFile == "" || rec.SnapshotSHA256 == "" {
		return nil, fmt.Errorf("migration %s has no rollback snapshot", migrationID)
	}
	sessionRel := "sessions/" + rec.SessionID + ".json"
	if err := s.restoreSnapshot(sessionRel, rec.SnapshotFile, rec.SnapshotSHA256); err != nil {
		return nil, err
	}
	at := s.timestamp()
	rec.Stages = append(rec.Stages, Stage{Name: "rollback", Status: StageOK, At: at, Detail: reason})
	rec.Status = StatusRolledBack
	rec.FailStage = "manual_rollback"
	rec.FailReason = reason
	rec.FinishedAt = at
	rec.Rollback = &RollbackInfo{
		Performed: true, Manual: true, At: at, Reason: reason,
		RestoredSHA256:      rec.SnapshotSHA256,
		RollbackPointStatus: RollbackRestored,
	}
	if rec.RollbackPointID != "" {
		points, err := s.Store.LoadRollbackPoints()
		if err != nil {
			return nil, err
		}
		for i := range points {
			if points[i].RollbackPointID == rec.RollbackPointID {
				points[i].Status = RollbackRestored
				points[i].Reason = reason
				break
			}
		}
		if err := s.Store.SaveRollbackPoints(points); err != nil {
			return nil, err
		}
	}
	if err := s.Store.SaveRecord(&rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

// RunDemo reseeds the canonical fixtures and exercises all three scenarios:
// a successful branch-graph migration, a manual rollback drill and a
// compatibility-blocked migration with automatic rollback.
func (s *Service) RunDemo() (*Report, error) {
	if err := s.SeedDemo(); err != nil {
		return nil, err
	}
	if _, err := s.MigrateSession("sess-demo-branch", "demo-branch"); err != nil {
		return nil, fmt.Errorf("demo branch scenario: %w", err)
	}
	manual, err := s.MigrateSession("sess-demo-manual", "demo-manual")
	if err != nil {
		return nil, fmt.Errorf("demo manual scenario: %w", err)
	}
	if _, err := s.Rollback(manual.MigrationID, DemoManualRollbackReason); err != nil {
		return nil, fmt.Errorf("demo manual rollback: %w", err)
	}
	if _, err := s.MigrateSession("sess-demo-rollback", "demo-rollback"); err != nil {
		return nil, fmt.Errorf("demo rollback scenario: %w", err)
	}
	return s.BuildReport()
}
