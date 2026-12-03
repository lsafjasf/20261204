// Package snapshot builds immutable, content-hashed snapshots of the
// context block set and appends them to a local JSON archive.
package snapshot

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"contextaudit/internal/domain"
	"contextaudit/internal/mask"
	"contextaudit/internal/token"
)

// Store appends snapshots to a JSON Lines archive on disk.
type Store struct {
	dir       string
	archive   string
	snapshots []domain.Snapshot
}

const archiveName = "snapshots.jsonl"

// NewStore opens (or creates) the append-only snapshot archive in dir.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create snapshot dir: %w", err)
	}
	s := &Store{dir: dir, archive: filepath.Join(dir, archiveName)}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	f, err := os.Open(s.archive)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var snap domain.Snapshot
		if err := json.Unmarshal(line, &snap); err != nil {
			return fmt.Errorf("corrupt snapshot archive: %w", err)
		}
		s.snapshots = append(s.snapshots, snap)
	}
	return scanner.Err()
}

func contentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// Build creates a snapshot from the current block set without writing it.
func (s *Store) Build(blocks []domain.Block, reason string) domain.Snapshot {
	index := len(s.snapshots)
	prevID := ""
	if index > 0 {
		prevID = s.snapshots[index-1].ID
	}

	records := make([]domain.BlockRecord, 0, len(blocks))
	total := 0
	for i, block := range blocks {
		tokens := token.Count(block.Content)
		total += tokens
		records = append(records, domain.BlockRecord{
			Sequence:    i + 1,
			BlockID:     block.ID,
			SourceKind:  block.Source.Kind,
			SourceLabel: mask.Label(block.Source, block.Sensitive),
			Sensitive:   block.Sensitive,
			Priority:    block.Priority,
			Tokens:      tokens,
			Version:     block.Version,
			ContentHash: contentHash(block.Content),
		})
	}

	snap := domain.Snapshot{
		Index:       index,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339Nano),
		PrevID:      prevID,
		Reason:      reason,
		Records:     records,
		TotalTokens: total,
	}
	snap.ID = computeID(snap)
	return snap
}

func computeID(snap domain.Snapshot) string {
	payload := struct {
		CreatedAt   string               `json:"created_at"`
		Index       int                  `json:"index"`
		PrevID      string               `json:"prev_id"`
		Reason      string               `json:"reason"`
		TotalTokens int                  `json:"total_tokens"`
		Records     []domain.BlockRecord `json:"records"`
	}{snap.CreatedAt, snap.Index, snap.PrevID, snap.Reason, snap.TotalTokens, snap.Records}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Save appends the snapshot. Snapshots are immutable: an ID that already
// exists is skipped, and a conflicting index or broken prev link is
// rejected so history cannot be silently rewritten.
func (s *Store) Save(snap domain.Snapshot) error {
	if computeID(snap) != snap.ID {
		return errors.New("snapshot content does not match its id")
	}
	if snap.Index != len(s.snapshots) {
		return fmt.Errorf("snapshot index %d out of order, expected %d", snap.Index, len(s.snapshots))
	}
	if snap.Index > 0 && snap.PrevID != s.snapshots[snap.Index-1].ID {
		return errors.New("snapshot prev_id does not match the latest archive entry")
	}
	for _, existing := range s.snapshots {
		if existing.ID == snap.ID {
			return errors.New("snapshot id already archived")
		}
	}

	line, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("marshal snapshot: %w", err)
	}
	line = append(line, '\n')
	f, err := os.OpenFile(s.archive, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open archive for append: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(line); err != nil {
		return fmt.Errorf("append snapshot: %w", err)
	}
	s.snapshots = append(s.snapshots, snap)
	return nil
}

// All returns every archived snapshot in order.
func (s *Store) All() []domain.Snapshot {
	out := make([]domain.Snapshot, len(s.snapshots))
	copy(out, s.snapshots)
	return out
}

// VerifyChain recomputes every snapshot ID and checks the prev-id links,
// proving archived history has not been tampered with.
func (s *Store) VerifyChain() error {
	prevID := ""
	for i, snap := range s.snapshots {
		if snap.Index != i {
			return fmt.Errorf("snapshot %d has index %d", i, snap.Index)
		}
		if snap.PrevID != prevID {
			return fmt.Errorf("snapshot %d has broken prev link", i)
		}
		if computeID(snap) != snap.ID {
			return fmt.Errorf("snapshot %d content hash mismatch", i)
		}
		prevID = snap.ID
	}
	return nil
}

// Dir returns the archive directory.
func (s *Store) Dir() string { return s.dir }
