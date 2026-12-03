package recall

import (
	"testing"

	"embedding-migration/internal/corpus"
	"embedding-migration/internal/index"
	"embedding-migration/internal/vec"
)

// craftIndexes builds two tiny indexes where the new index separates
// relevant documents better than the old one.
func craftIndexes(t *testing.T) (*index.VersionIndex, *index.VersionIndex, []corpus.Query) {
	t.Helper()
	oldIdx := index.New(index.Meta{VersionID: "v1", ModelID: "old", Dim: 2, Metric: vec.MetricCosine})
	newIdx := index.New(index.Meta{VersionID: "v2", ModelID: "new", Dim: 3, Metric: vec.MetricCosine})
	// Documents: r1/r2 are relevant to q; noise docs distract. The old
	// space poorly represents r2, so a noise doc outranks it at k=2.
	oldDocs := map[string][]float64{
		"r1": {1.0, 0.0},
		"r2": {0.05, 1.0},
		"n1": {0.9, 0.1},
		"n2": {0.1, 0.9},
	}
	for id, v := range oldDocs {
		if err := oldIdx.Add(id, id, v); err != nil {
			t.Fatal(err)
		}
	}
	newDocs := map[string][]float64{
		"r1": {1.0, 0.0, 0.0},
		"r2": {0.98, 0.1, 0.05},
		"n1": {0.0, 1.0, 0.0},
		"n2": {0.0, 0.0, 1.0},
	}
	for id, v := range newDocs {
		if err := newIdx.Add(id, id, v); err != nil {
			t.Fatal(err)
		}
	}
	qs := []corpus.Query{{ID: "q1", Text: "q", Relevant: []string{"r1", "r2"}}}
	return oldIdx, newIdx, qs
}

func TestEvaluateRecallAndGate(t *testing.T) {
	oldIdx, newIdx, qs := craftIndexes(t)
	oldQ := func(string) ([]float64, error) { return []float64{1, 0}, nil }
	newQ := func(string) ([]float64, error) { return []float64{1, 0, 0}, nil }
	rep, err := Evaluate(oldIdx, newIdx, qs, oldQ, newQ, []int{1, 2}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rep.QueryCount != 1 || len(rep.PerK) != 2 {
		t.Fatalf("unexpected report shape: %+v", rep)
	}
	byK := map[int]KScore{}
	for _, r := range rep.PerK {
		byK[r.K] = r
	}
	// At k=2 the old index returns r1 + noise n1 => old recall@2 = 1/2;
	// the new index returns r1,r2 as top2 => new recall@2 = 1.0.
	if byK[2].OldRecall != 0.5 {
		t.Fatalf("old recall@2 = %v; want 0.5", byK[2].OldRecall)
	}
	if byK[2].NewRecall != 1.0 {
		t.Fatalf("new recall@2 = %v; want 1", byK[2].NewRecall)
	}
	if !rep.Gate.Pass || rep.Gate.PrimaryK != 2 {
		t.Fatalf("gate should pass at primary k=2: %+v", rep.Gate)
	}
	if len(rep.Queries) != 1 || len(rep.Queries[0].OldTop) != 2 {
		t.Fatalf("per-query detail missing: %+v", rep.Queries)
	}
}

func TestGateBlocksWhenNewWorse(t *testing.T) {
	oldIdx, newIdx, qs := craftIndexes(t)
	// Force the new query toward the noise direction so new recall is 0.
	newQ := func(string) ([]float64, error) { return []float64{0, 1, 0}, nil }
	oldQ := func(string) ([]float64, error) { return []float64{1, 0}, nil }
	rep, err := Evaluate(oldIdx, newIdx, qs, oldQ, newQ, []int{1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Gate.Pass {
		t.Fatalf("gate must fail when new recall is worse: %+v", rep.Gate)
	}
	if rep.PerK[0].NewRecall != 0 || rep.PerK[0].OldRecall != 0.5 {
		t.Fatalf("k=1 recalls old=%v new=%v; want old=0.5 new=0", rep.PerK[0].OldRecall, rep.PerK[0].NewRecall)
	}
}
