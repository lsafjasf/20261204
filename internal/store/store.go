package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"searchfault/internal/faults"
)

type Store struct {
	root string
	mu   sync.Mutex
}

func New(root string) (*Store, error) {
	if root == "" {
		return nil, errors.New("data directory is required")
	}
	failuresDir := filepath.Join(root, "failures")
	comparisonsDir := filepath.Join(root, "comparisons")
	if err := os.MkdirAll(failuresDir, 0o755); err != nil {
		return nil, fmt.Errorf("create failures directory: %w", err)
	}
	if err := os.MkdirAll(comparisonsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create comparisons directory: %w", err)
	}
	return &Store{root: root}, nil
}

func (s *Store) Root() string {
	return s.root
}

func (s *Store) FaultPath(faultID string) (string, error) {
	if err := validID(faultID); err != nil {
		return "", err
	}
	return filepath.Join(s.root, "failures", faultID+".json"), nil
}

func (s *Store) ComparisonPath(faultID string) (string, error) {
	if err := validID(faultID); err != nil {
		return "", err
	}
	return filepath.Join(s.root, "comparisons", faultID+".json"), nil
}

func (s *Store) SaveEvidence(ctx context.Context, evidence *faults.Evidence) error {
	if evidence == nil {
		return errors.New("evidence is nil")
	}
	if err := validID(evidence.FaultID); err != nil {
		return err
	}
	if len(evidence.Attempts) == 0 {
		return errors.New("evidence has no attempts")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.FaultPath(evidence.FaultID)
	if err != nil {
		return err
	}
	if existing, err := loadEvidenceFile(path); err == nil {
		if err := ensureAppendOnly(existing, evidence); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if evidence.SchemaVersion == 0 {
		evidence.SchemaVersion = faults.SchemaVersion
	}
	return writeJSONAtomic(path, evidence)
}

func (s *Store) LoadEvidence(ctx context.Context, faultID string) (*faults.Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := s.FaultPath(faultID)
	if err != nil {
		return nil, err
	}
	return loadEvidenceFile(path)
}

func (s *Store) ListEvidence(ctx context.Context) ([]*faults.Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.root, "failures")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read failures directory: %w", err)
	}
	evidence := make([]*faults.Evidence, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		item, err := loadEvidenceFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		evidence = append(evidence, item)
	}
	sort.Slice(evidence, func(i, j int) bool {
		return evidence[i].UpdatedAt.After(evidence[j].UpdatedAt)
	})
	return evidence, nil
}

func (s *Store) AppendComparison(ctx context.Context, comparison faults.Comparison) error {
	if err := validID(comparison.FaultID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.ComparisonPath(comparison.FaultID)
	if err != nil {
		return err
	}
	bundle := faults.ComparisonBundle{
		SchemaVersion: faults.SchemaVersion,
		FaultID:       comparison.FaultID,
	}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &bundle); err != nil {
			return fmt.Errorf("decode comparison file %s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read comparison file %s: %w", path, err)
	}
	if comparison.SchemaVersion == 0 {
		comparison.SchemaVersion = faults.SchemaVersion
	}
	bundle.Comparisons = append(bundle.Comparisons, comparison)
	return writeJSONAtomic(path, bundle)
}

func (s *Store) LoadComparisons(ctx context.Context, faultID string) (faults.ComparisonBundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return faults.ComparisonBundle{}, err
	}
	path, err := s.ComparisonPath(faultID)
	if err != nil {
		return faults.ComparisonBundle{}, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return faults.ComparisonBundle{
			SchemaVersion: faults.SchemaVersion,
			FaultID:       faultID,
		}, nil
	}
	if err != nil {
		return faults.ComparisonBundle{}, fmt.Errorf("read comparison file %s: %w", path, err)
	}
	var bundle faults.ComparisonBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return faults.ComparisonBundle{}, fmt.Errorf("decode comparison file %s: %w", path, err)
	}
	return bundle, nil
}

func loadEvidenceFile(path string) (*faults.Evidence, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var evidence faults.Evidence
	if err := json.Unmarshal(raw, &evidence); err != nil {
		return nil, fmt.Errorf("decode evidence file %s: %w", path, err)
	}
	return &evidence, nil
}

func ensureAppendOnly(existing, next *faults.Evidence) error {
	if len(next.Attempts) < len(existing.Attempts) {
		return errors.New("evidence history cannot be truncated")
	}
	for index := range existing.Attempts {
		oldRaw, err := json.Marshal(existing.Attempts[index])
		if err != nil {
			return err
		}
		newRaw, err := json.Marshal(next.Attempts[index])
		if err != nil {
			return err
		}
		if !bytes.Equal(oldRaw, newRaw) {
			return fmt.Errorf("historical attempt %q was modified", existing.Attempts[index].ID)
		}
	}
	seen := make(map[string]bool, len(next.Attempts))
	for _, attempt := range next.Attempts {
		if attempt.ID == "" {
			return errors.New("attempt id is required")
		}
		if seen[attempt.ID] {
			return fmt.Errorf("duplicate attempt id %q", attempt.ID)
		}
		seen[attempt.ID] = true
	}
	return nil
}

func validID(value string) error {
	if value == "" || len(value) > 128 {
		return errors.New("invalid id length")
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '-' || character == '_' {
			continue
		}
		return fmt.Errorf("invalid character %q in id", character)
	}
	return nil
}

func writeJSONAtomic(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".tmp-*.json")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(raw); err != nil {
		temp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := temp.Chmod(0o644); err != nil {
		temp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
