package evidence

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func fixedClock() (func() time.Time, *time.Time) {
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return func() time.Time { return base }, &base
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	clock, _ := fixedClock()
	s.SetNow(clock)
	return s
}

func sampleAdd(stance Stance, title string) AddInput {
	return AddInput{
		Conclusion: "方案 A 可行",
		Stance:     stance,
		Source:     "mock://test",
		Title:      title,
		Content:    "fixture",
		Confidence: ConfidenceMedium,
		Scope:      "测试范围",
	}
}

func TestAddKeepsParallelVersions(t *testing.T) {
	s := newTestStore(t)
	first, err := s.Add(sampleAdd(StanceSupport, "初版"))
	if err != nil {
		t.Fatalf("add first: %v", err)
	}
	second, err := s.Add(func() AddInput {
		in := sampleAdd(StanceSupport, "新版")
		in.Supersedes = first.ID
		return in
	}())
	if err != nil {
		t.Fatalf("add second: %v", err)
	}

	if first.Version != 1 || second.Version != 2 {
		t.Fatalf("versions = %d, %d, want 1, 2", first.Version, second.Version)
	}
	if second.Supersedes != first.ID {
		t.Fatalf("supersedes = %q, want %q", second.Supersedes, first.ID)
	}
	if got := len(s.All()); got != 2 {
		t.Fatalf("stored versions = %d, want both retained", got)
	}
}

func TestConfidenceScopeAndLockAudited(t *testing.T) {
	s := newTestStore(t)
	e, _ := s.Add(sampleAdd(StanceAgainst, "反例"))

	if _, err := s.SetConfidence(e.ID, ConfidenceHigh); err != nil {
		t.Fatalf("confidence: %v", err)
	}
	if _, err := s.SetScope(e.ID, "华东区域"); err != nil {
		t.Fatalf("scope: %v", err)
	}
	if _, err := s.SetLocked(e.ID, true); err != nil {
		t.Fatalf("lock: %v", err)
	}

	got, err := s.Get(e.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Confidence != ConfidenceHigh || got.Scope != "华东区域" || !got.Locked {
		t.Fatalf("unexpected state: %+v", got)
	}

	actions := map[AuditAction]bool{}
	for _, a := range s.Audit() {
		actions[a.Action] = true
	}
	for _, want := range []AuditAction{AuditAdd, AuditConfidence, AuditScope, AuditLock} {
		if !actions[want] {
			t.Fatalf("audit missing action %q, got %+v", want, s.Audit())
		}
	}
}

func TestLockedEvidenceRejectsMutationAndSupersede(t *testing.T) {
	s := newTestStore(t)
	e, _ := s.Add(sampleAdd(StanceSupport, "关键证据"))
	if _, err := s.SetLocked(e.ID, true); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := s.SetConfidence(e.ID, ConfidenceLow); !errors.Is(err, ErrLocked) {
		t.Fatalf("confidence err = %v, want ErrLocked", err)
	}
	if _, err := s.SetScope(e.ID, "其它范围"); !errors.Is(err, ErrLocked) {
		t.Fatalf("scope err = %v, want ErrLocked", err)
	}
	next := sampleAdd(StanceSupport, "接替版")
	next.Supersedes = e.ID
	if _, err := s.Add(next); !errors.Is(err, ErrLocked) {
		t.Fatalf("supersede err = %v, want ErrLocked", err)
	}
}

func TestPersistAndReopen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	clock, _ := fixedClock()
	s.SetNow(clock)
	e, _ := s.Add(sampleAdd(StanceUnknown, "待核实"))
	_, _ = s.SetLocked(e.ID, true)

	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, err := reopened.Get(e.ID)
	if err != nil {
		t.Fatalf("get after reopen: %v", err)
	}
	if !got.Locked || got.Confidence != ConfidenceMedium {
		t.Fatalf("persisted state mismatch: %+v", got)
	}
	if len(reopened.Audit()) != 2 {
		t.Fatalf("audit entries = %d, want 2", len(reopened.Audit()))
	}
}
