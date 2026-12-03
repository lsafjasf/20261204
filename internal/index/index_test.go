package index

import (
	"testing"

	"embedding-migration/internal/vec"
)

func testMeta(id string, dim int, metric vec.Metric) Meta {
	return Meta{VersionID: id, ModelID: "m-" + id, ModelName: id, Dim: dim,
		Normalization: "l2", Metric: metric, Status: StatusActive}
}

func TestVersionIndexSearchAndDimensionGuard(t *testing.T) {
	idx := New(testMeta("v1", 3, vec.MetricCosine))
	if err := idx.Add("d1", "one", []float64{1, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if err := idx.Add("d2", "two", []float64{0, 1, 0}); err != nil {
		t.Fatal(err)
	}
	if err := idx.Add("d3", "three", []float64{0, 0, 1}); err != nil {
		t.Fatal(err)
	}
	if err := idx.Add("bad", "bad", []float64{1, 2}); err == nil {
		t.Fatal("expected dimension mismatch on Add")
	}
	hits, err := idx.Search([]float64{0.9, 0.1, 0}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].DocID != "d1" {
		t.Fatalf("unexpected top hits: %+v", hits)
	}
	if hits[0].Rank != 1 || hits[1].Rank != 2 {
		t.Fatalf("ranks not sequential: %+v", hits)
	}
	if _, err := idx.Search([]float64{1, 0}, 1); err == nil {
		t.Fatal("expected query dimension mismatch")
	}
	if idx.Len() != 3 || idx.Meta().DocCount != 3 {
		t.Fatalf("len = %d meta doccount = %d", idx.Len(), idx.Meta().DocCount)
	}
}

func TestRegistryKeepsVersionsSeparate(t *testing.T) {
	reg := NewRegistry()
	old := New(testMeta("v1", 4, vec.MetricDot))
	new := New(testMeta("v2", 8, vec.MetricCosine))
	if err := old.Add("old-doc", "old", []float64{1, 1, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if err := new.Add("new-doc", "new", make([]float64, 8)); err != nil {
		t.Fatal(err)
	}
	if err := reg.Put(old, false); err != nil {
		t.Fatal(err)
	}
	if err := reg.Put(new, false); err != nil {
		t.Fatal(err)
	}
	if err := reg.Put(old, false); err == nil {
		t.Fatal("duplicate registration should fail without replace")
	}
	if ids := reg.IDs(); len(ids) != 2 || ids[0] != "v1" || ids[1] != "v2" {
		t.Fatalf("ids = %v", ids)
	}
	gotOld, ok := reg.Get("v1")
	if !ok || gotOld.Len() != 1 {
		t.Fatalf("v1 lookup failed: ok=%v", ok)
	}
	// Querying v1 must never see v2 documents and vice versa.
	oldHits, err := gotOld.Search([]float64{1, 1, 0, 0}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(oldHits) != 1 || oldHits[0].DocID != "old-doc" {
		t.Fatalf("v1 search leaked/crossed: %+v", oldHits)
	}
	if _, ok := reg.Get("v-missing"); ok {
		t.Fatal("missing version should not be found")
	}
	metas := reg.List()
	if metas[0].Dim != 4 || metas[1].Dim != 8 {
		t.Fatalf("registry metas wrong: %+v", metas)
	}
}

func TestDotMetricScoresMagnitude(t *testing.T) {
	idx := New(testMeta("v1", 2, vec.MetricDot))
	_ = idx.Add("big", "big", []float64{2, 0})
	_ = idx.Add("small", "small", []float64{1, 0})
	hits, err := idx.Search([]float64{1, 0}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if hits[0].DocID != "big" || hits[0].Score <= hits[1].Score {
		t.Fatalf("dot metric should rank larger magnitude first: %+v", hits)
	}
}
