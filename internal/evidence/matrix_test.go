package evidence

import (
	"testing"
	"time"
)

func TestBuildMatrixGroupsAndVersions(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	evs := []Evidence{
		{ID: "a", Conclusion: "C1", Stance: StanceSupport, Source: "s1", Title: "支持 1", Version: 1, UpdatedAt: now, Confidence: ConfidenceMedium},
		{ID: "b", Conclusion: "C1", Stance: StanceSupport, Source: "s1", Title: "支持 2", Version: 2, Supersedes: "a", UpdatedAt: now, Confidence: ConfidenceMedium},
		{ID: "c", Conclusion: "C1", Stance: StanceAgainst, Source: "s2", Title: "反对", Version: 1, UpdatedAt: now, Confidence: ConfidenceLow},
		{ID: "d", Conclusion: "C1", Stance: StanceUnknown, Source: "s3", Title: "未知", Version: 1, UpdatedAt: now, Confidence: ConfidenceLow},
		{ID: "e", Conclusion: "C1", Stance: StanceSupport, Source: "s4", Title: "过期", Version: 1, UpdatedAt: now, ExpiresAt: &past, Confidence: ConfidenceLow},
	}

	m := BuildMatrix(evs, now)
	support := m.Cells[CellKey("C1", StanceSupport)]
	if support.Count != 2 || support.Evidence[0].ID != "a" || support.Evidence[1].ID != "b" {
		t.Fatalf("parallel versions not retained side by side: %+v", support.Evidence)
	}
	if m.Cells[CellKey("C1", StanceAgainst)].Count != 1 {
		t.Fatalf("against cell count mismatch")
	}
	if m.Cells[CellKey("C1", StanceUnknown)].Count != 1 {
		t.Fatalf("unknown cell count mismatch")
	}
	expired := m.Cells[CellKey("C1", "expired")]
	if expired.Count != 1 || expired.Evidence[0].ID != "e" {
		t.Fatalf("expired grouping mismatch: %+v", expired.Evidence)
	}
	if support.Hash == "" || len(support.Hash) != 16 {
		t.Fatalf("cell hash not computed: %q", support.Hash)
	}
}

func TestRefreshOnlyAffectedCells(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	evs := []Evidence{
		{ID: "a", Conclusion: "C1", Stance: StanceSupport, Source: "s1", Title: "A", Version: 1, UpdatedAt: now, Confidence: ConfidenceMedium},
		{ID: "b", Conclusion: "C2", Stance: StanceAgainst, Source: "s2", Title: "B", Version: 1, UpdatedAt: now, Confidence: ConfidenceLow},
	}
	m := BuildMatrix(evs, now)
	untouched := m.Cells[CellKey("C2", StanceAgainst)]
	beforeHash := untouched.Hash

	updated := append(evs, Evidence{
		ID: "c", Conclusion: "C1", Stance: StanceSupport, Source: "s3", Title: "C",
		Version: 1, UpdatedAt: now.Add(time.Minute), Confidence: ConfidenceHigh,
	})
	refreshed := RefreshCell(m, updated, now, nil, "c")
	if len(refreshed) != 1 || refreshed[0] != CellKey("C1", StanceSupport) {
		t.Fatalf("refreshed = %v, want only C1/support", refreshed)
	}
	if m.Cells[CellKey("C1", StanceSupport)].Count != 2 {
		t.Fatalf("new evidence not reflected in cell")
	}
	if m.Cells[CellKey("C2", StanceAgainst)].Hash != beforeHash {
		t.Fatalf("unaffected cell hash changed")
	}
}

func TestRefreshHandlesCellMovingToExpired(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	expiry := now.Add(time.Minute)
	evs := []Evidence{
		{ID: "a", Conclusion: "C1", Stance: StanceSupport, Source: "s1", Title: "A", Version: 1, UpdatedAt: now, ExpiresAt: &expiry, Confidence: ConfidenceMedium},
	}
	m := BuildMatrix(evs, now)
	if m.Cells[CellKey("C1", StanceSupport)].Count != 1 {
		t.Fatalf("expected evidence in support before expiry")
	}

	later := now.Add(2 * time.Minute)
	stale := CellKey("C1", StanceSupport)
	refreshed := RefreshCell(m, evs, later, []string{stale}, "a")
	refreshedSet := map[string]bool{}
	for _, k := range refreshed {
		refreshedSet[k] = true
	}
	if !refreshedSet[stale] || !refreshedSet[CellKey("C1", "expired")] {
		t.Fatalf("refreshed = %v, want support and expired cells", refreshed)
	}
	if m.Cells[CellKey("C1", StanceSupport)].Count != 0 {
		t.Fatalf("support cell should be empty after expiry")
	}
	if m.Cells[CellKey("C1", "expired")].Count != 1 {
		t.Fatalf("expired cell should hold the evidence")
	}
}
