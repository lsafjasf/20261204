package recall

import (
	"context"
	"testing"
)

func testStore() *MockStore {
	return NewMockStore([]Doc{
		{DocID: "d1", Title: "A", IndexID: "i1", Keywords: []string{"账单"}, BaseScore: 0.86},
		{DocID: "d1", Title: "A old", IndexID: "i2", Keywords: []string{"账单"}, BaseScore: 0.82},
		{DocID: "d2", Title: "B", IndexID: "i1", Keywords: []string{"账单"}, BaseScore: 0.9},
		{DocID: "d3", Title: "C", IndexID: "i2", Keywords: []string{"账单"}, BaseScore: 0.2},
	})
}

func TestParallelRecallAndCompare(t *testing.T) {
	store := testStore()
	raw := Parallel(context.Background(), store, []string{"i1", "i2"}, "账单问题")
	if len(raw) != 2 {
		t.Fatalf("expected results from 2 indexes, got %d", len(raw))
	}

	compared := Compare(raw)
	if len(compared) != 2 {
		t.Fatalf("d3 should be filtered by confidence floor, got %d entries", len(compared))
	}

	// d2 单路最高分 0.95，但 d1 有双来源互证；排序依据是调整分而非单路最高分。
	if compared[0].DocID != "d1" {
		t.Fatalf("corroborated d1 should rank first, got %s", compared[0].DocID)
	}
	if !compared[0].Corroborated || len(compared[0].Sources) != 2 {
		t.Fatal("d1 must keep both index sources")
	}

	var d2 *Compared
	for i := range compared {
		if compared[i].DocID == "d2" {
			d2 = &compared[i]
		}
	}
	if d2 == nil {
		t.Fatal("d2 should still be retained for review even without corroboration")
	}
	if d2.BestConfidence <= compared[0].BestConfidence {
		t.Fatal("test premise: d2 has the higher single best confidence")
	}
}

func TestConfidenceFloorFiltersLowCandidates(t *testing.T) {
	store := testStore()
	candidates, err := store.Query(context.Background(), "i2", "账单问题")
	if err != nil {
		t.Fatal(err)
	}
	var foundLow bool
	for _, candidate := range candidates {
		if candidate.DocID == "d3" {
			foundLow = true
			if candidate.Confidence >= ConfidenceFloor {
				t.Fatalf("d3 confidence %f should be below floor", candidate.Confidence)
			}
		}
	}
	if !foundLow {
		t.Fatal("d3 should be recalled raw, then removed during compare")
	}
}
