package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
)

// Sentinel errors mapped to HTTP status codes.
var (
	ErrBadPackage       = errors.New("memory: invalid export package")
	ErrValidation       = errors.New("memory: validation failed")
	ErrRunRolledBack    = errors.New("memory: migration run already rolled back")
	ErrConflictResolved = errors.New("memory: conflict already resolved")
)

// Service wires the JSON store, the local legacy mock and all memory
// lifecycle operations used by the CLI and HTTP layer.
type Service struct {
	store    *Store
	legacy   *LegacyMock
	exporter string
}

// NewService opens dataDir, seeds the bundled legacy snapshot when needed
// and returns a Service.
func NewService(dataDir, exporter string) (*Service, error) {
	if exporter == "" {
		exporter = "memoryctl"
	}
	st, err := NewStore(dataDir)
	if err != nil {
		return nil, err
	}
	lm, err := NewLegacyMock(dataDir)
	if err != nil {
		return nil, err
	}
	return &Service{store: st, legacy: lm, exporter: exporter}, nil
}

// Store exposes the underlying store (tests/CLI helpers).
func (s *Service) Store() *Store { return s.store }

// Legacy exposes the local mock source.
func (s *Service) Legacy() *LegacyMock { return s.legacy }

// Health is a lightweight liveness payload.
func (s *Service) Health() map[string]any {
	st := s.store.StateSnapshot()
	return map[string]any{
		"status":          "ok",
		"service":         "long-term-memory",
		"go_stdlib_only":  true,
		"memories":        len(st.Memories),
		"tombstones":      len(st.Tombstones),
		"data_dir":        s.store.DataDir(),
		"server_time_utc": timestamp(),
	}
}

// ListMemories returns memories filtered by scope type and scope id
// (empty filters match everything).
func (s *Service) ListMemories(scopeType, scopeID string) []Memory {
	st := s.store.StateSnapshot()
	out := []Memory{}
	for _, m := range st.Memories {
		if scopeType != "" && m.Scope.Type != scopeType {
			continue
		}
		if scopeID != "" && m.Scope.ID != scopeID {
			continue
		}
		out = append(out, m)
	}
	return out
}

// GetMemory returns one memory by id.
func (s *Service) GetMemory(id string) (Memory, error) {
	st := s.store.StateSnapshot()
	if _, m := findMemory(&st, id); m != nil {
		return *m, nil
	}
	return Memory{}, fmt.Errorf("%w: %s", ErrNotFound, id)
}

// Tombstones returns all clear records.
func (s *Service) Tombstones() []Tombstone {
	return s.store.StateSnapshot().Tombstones
}

// DeleteMemory removes a memory and records a tombstone so future imports
// and migrations cannot restore it. Repeated deletion is idempotent.
func (s *Service) DeleteMemory(id, reason, source string) (Tombstone, error) {
	if id == "" {
		return Tombstone{}, fmt.Errorf("%w: missing memory id", ErrValidation)
	}
	if reason == "" {
		reason = "用户主动清除"
	}
	var result Tombstone
	_, err := s.store.withState(func(st *State) error {
		if _, t := findTombstone(st, id); t != nil {
			result = *t
			return nil
		}
		idx, m := findMemory(st, id)
		if m == nil {
			return fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		result = Tombstone{
			MemoryID:  id,
			DeletedAt: timestamp(),
			Reason:    reason,
			Source:    source,
		}
		st.Memories = append(st.Memories[:idx], st.Memories[idx+1:]...)
		st.Tombstones = append(st.Tombstones, result)
		return nil
	})
	return result, err
}

// Export builds a checksummed portable package of all active memories and
// tombstones and persists it under exports/.
func (s *Service) Export() (*ExportPackage, string, error) {
	st := s.store.StateSnapshot()
	pkg := &ExportPackage{
		Format:         "lt-memory-export",
		PackageVersion: 1,
		SchemaVersion:  2,
		ExportID:       newExportID(),
		ExportedAt:     timestamp(),
		Exporter:       s.exporter,
		Memories:       st.Memories,
		Tombstones:     st.Tombstones,
	}
	if pkg.Memories == nil {
		pkg.Memories = []Memory{}
	}
	if pkg.Tombstones == nil {
		pkg.Tombstones = []Tombstone{}
	}
	sum, err := packageChecksum(pkg)
	if err != nil {
		return nil, "", err
	}
	pkg.Checksum = sum
	rel := filepath.ToSlash(filepath.Join(exportsDir, pkg.ExportID+".json"))
	written, err := s.store.WriteJSON(rel, pkg)
	if err != nil {
		return nil, "", err
	}
	return pkg, written, nil
}

// ParseExportPackage decodes an export package from JSON bytes.
func ParseExportPackage(raw []byte) (*ExportPackage, error) {
	var pkg ExportPackage
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadPackage, err)
	}
	if pkg.Format != "lt-memory-export" {
		return nil, fmt.Errorf("%w: format must be lt-memory-export", ErrBadPackage)
	}
	if pkg.PackageVersion != 1 {
		return nil, fmt.Errorf("%w: unsupported package_version %d", ErrBadPackage, pkg.PackageVersion)
	}
	return &pkg, nil
}

// ImportPackage merges an export package into the store. Tombstones in the
// local state (and in the package) win: cleared memory ids are never
// restored, even when the package still contains their content.
func (s *Service) ImportPackage(pkg *ExportPackage) (*ImportReport, error) {
	if pkg == nil {
		return nil, fmt.Errorf("%w: empty package", ErrBadPackage)
	}
	report := &ImportReport{
		Format:         "lt-memory-import-report",
		ImportID:       newImportID(),
		PackageID:      pkg.ExportID,
		ImportedAt:     timestamp(),
		SkippedDeleted: []SkippedDeleted{},
		Invalid:        []ImportInvalid{},
		ChecksumOK:     verifyChecksum(pkg),
	}

	_, err := s.store.withState(func(st *State) error {
		// Merge package tombstones first; deletion records are authoritative.
		existingTomb := map[string]int{}
		for i := range st.Tombstones {
			existingTomb[st.Tombstones[i].MemoryID] = i
		}
		for _, t := range pkg.Tombstones {
			if t.MemoryID == "" {
				continue
			}
			if _, ok := existingTomb[t.MemoryID]; ok {
				continue
			}
			if t.DeletedAt == "" {
				t.DeletedAt = report.ImportedAt
			}
			st.Tombstones = append(st.Tombstones, t)
			existingTomb[t.MemoryID] = len(st.Tombstones) - 1
			report.TombstonesMerged++
		}

		for _, incoming := range pkg.Memories {
			if reason := validateImportMemory(incoming); reason != "" {
				report.Invalid = append(report.Invalid, ImportInvalid{MemoryID: incoming.ID, Reason: reason})
				continue
			}
			if ti, tomb := findTombstone(st, incoming.ID); tomb != nil {
				_ = ti
				report.SkippedDeleted = append(report.SkippedDeleted, SkippedDeleted{
					MemoryID:    incoming.ID,
					LegacyID:    "",
					SessionID:   incoming.Scope.ID,
					Reason:      "memory was cleared (tombstone); import must not restore cleared content",
					TombstoneAt: tomb.DeletedAt,
				})
				continue
			}
			if incoming.Sources == nil {
				incoming.Sources = []SourceRef{}
			}
			if incoming.Tags == nil {
				incoming.Tags = []string{}
			}
			if incoming.SchemaVersion == 0 {
				incoming.SchemaVersion = 2
			}
			if incoming.Revision == 0 {
				incoming.Revision = 1
			}
			idx, current := findMemory(st, incoming.ID)
			if current == nil {
				st.Memories = append(st.Memories, incoming)
				report.Added++
				continue
			}
			if memoriesEqual(*current, incoming) {
				report.Unchanged++
				continue
			}
			st.Memories[idx] = incoming
			report.Updated++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rel := filepath.ToSlash(filepath.Join(importsDirV2, report.ImportID+".json"))
	report.ArchiveFile = rel
	if _, werr := s.store.WriteJSON(rel, report); werr != nil {
		return nil, werr
	}
	return report, nil
}

func validateImportMemory(m Memory) string {
	if m.ID == "" {
		return "missing memory id"
	}
	if m.Content == "" {
		return "empty content"
	}
	if m.Scope.Type == "" || m.Scope.ID == "" {
		return "scope type/id required"
	}
	if len(m.Sources) == 0 {
		return "at least one source reference required"
	}
	return ""
}

func memoriesEqual(a, b Memory) bool {
	ra, _ := canonicalJSON(a)
	rb, _ := canonicalJSON(b)
	return string(ra) == string(rb)
}

// ArchiveFiles lists versioned JSON archives and data artifacts.
func (s *Service) ArchiveFiles() ([]ArchiveFile, error) {
	return s.store.ListArchiveFiles()
}
