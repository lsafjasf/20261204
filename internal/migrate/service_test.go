package migrate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"embedding-migration/internal/index"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	svc, err := New(context.Background(), Config{
		DataDir:       t.TempDir(),
		Ks:            []int{1, 3, 5, 10},
		GateTolerance: 0,
		Workers:       4,
	})
	if err != nil {
		t.Fatalf("New service: %v", err)
	}
	return svc
}

func TestBootstrapMappingAndStrictSearch(t *testing.T) {
	svc := newTestService(t)
	m := svc.Mapping()
	if m.ActiveVersion != "v1" {
		t.Fatalf("initial active = %q; want v1", m.ActiveVersion)
	}
	if len(m.Documents) != 192 {
		t.Fatalf("mapped documents = %d; want 192", len(m.Documents))
	}
	if ref, ok := m.Documents["doc-001"].Versions["v1"]; !ok || ref.Dim != 256 {
		t.Fatalf("doc-001 v1 ref missing/wrong: %+v", m.Documents["doc-001"])
	}

	res, err := svc.Search(context.Background(), "v1", "HNSW 图索引邻接表剪枝", 3)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version.VersionID != "v1" || res.Version.Dim != 256 || len(res.Hits) != 3 {
		t.Fatalf("unexpected v1 search result: %+v", res.Version)
	}
	if res.Hits[0].Score < res.Hits[1].Score {
		t.Fatal("search hits must be sorted by descending score")
	}

	if _, err := svc.Search(context.Background(), "  ", "query", 3); !errors.Is(err, ErrVersionRequired) {
		t.Fatalf("empty version error = %v; want ErrVersionRequired", err)
	}
	if _, err := svc.Search(context.Background(), "v1", "  ", 3); !errors.Is(err, ErrQueryRequired) {
		t.Fatalf("empty query error = %v; want ErrQueryRequired", err)
	}
	_, err = svc.Search(context.Background(), "v9", "query", 3)
	if !errors.Is(err, index.ErrVersionNotFound) {
		t.Fatalf("unknown version error = %v; want index.ErrVersionNotFound", err)
	}
}

func TestCompareRecallRebuildAndRollback(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	cmp, err := svc.Compare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cmp.Old.Dim != 256 || cmp.New.Dim != 768 {
		t.Fatalf("dims = %d/%d", cmp.Old.Dim, cmp.New.Dim)
	}
	changed := map[string]bool{}
	for _, d := range cmp.Diffs {
		if d.Changed {
			changed[d.Key] = true
		}
	}
	for _, key := range []string{"dimension", "normalization", "metric"} {
		if !changed[key] {
			t.Fatalf("expected changed diff axis %s", key)
		}
	}
	if len(cmp.Distributions) != 2 {
		t.Fatalf("distributions = %d; want 2", len(cmp.Distributions))
	}
	for _, d := range cmp.Distributions {
		if d.Samples != 64*192 || len(d.Histogram) != 24 {
			t.Fatalf("distribution %s samples=%d bins=%d", d.VersionID, d.Samples, len(d.Histogram))
		}
	}

	rep, err := svc.RunRecall(ctx)
	if err != nil {
		t.Fatal(err)
	}
	k5 := rep.PerK[len(rep.PerK)-1]
	for _, r := range rep.PerK {
		if r.K == 5 {
			k5 = r
		}
	}
	if !rep.Gate.Pass || k5.NewRecall < 0.95 {
		t.Fatalf("new model should pass gate strongly: gate=%+v k5=%+v", rep.Gate, k5)
	}
	if k5.OldRecall >= k5.NewRecall {
		t.Fatalf("expected old recall %.3f < new %.3f", k5.OldRecall, k5.NewRecall)
	}
	if _, ok := svc.Registry().Get("v2"); !ok {
		t.Fatal("Compare/Recall should register v2 candidate index")
	}

	reb, err := svc.Rebuild(ctx)
	if err != nil {
		t.Fatalf("rebuild after passing gate: %v", err)
	}
	if reb.Promoted != "v2" || reb.ActiveVersion != "v2" || len(reb.Retained) != 1 || reb.Retained[0] != "v1" {
		t.Fatalf("unexpected rebuild result: %+v", reb)
	}
	st := svc.State()
	if st.ActiveVersion != "v2" {
		t.Fatalf("state active = %q; want v2", st.ActiveVersion)
	}
	status := map[string]string{}
	for _, m := range st.Versions {
		status[m.VersionID] = m.Status
	}
	if status["v2"] != index.StatusActive || status["v1"] != index.StatusRetained {
		t.Fatalf("statuses after rebuild = %v", status)
	}
	m := svc.Mapping()
	for id, dm := range m.Documents {
		if _, ok := dm.Versions["v2"]; !ok {
			t.Fatalf("document %s missing v2 mapping after rebuild", id)
		}
		if _, ok := dm.Versions["v1"]; !ok {
			t.Fatalf("document %s lost v1 mapping (version index retention)", id)
		}
	}

	// Both indexes remain queryable with strict single-version scope.
	r1, err := svc.Search(ctx, "v1", "召回评估 Recall@K 指标", 5)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := svc.Search(ctx, "v2", "召回评估 Recall@K 指标", 5)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Version.VersionID != "v1" || r2.Version.VersionID != "v2" {
		t.Fatal("search responses must echo the requested single version")
	}
	hnsw, err := svc.Search(ctx, "v2", "HNSW 图索引的邻接表剪枝实践", 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hnsw.Hits {
		if h.DocID < "doc-004" || h.DocID > "doc-006" {
			t.Fatalf("new model HNSW query should hit sub-hnsw-g2 docs, got %s", h.DocID)
		}
	}

	// Rollback by activating v1; both indexes stay live.
	rolled, err := svc.Activate(ctx, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if rolled.ActiveVersion != "v1" {
		t.Fatalf("rollback active = %q; want v1", rolled.ActiveVersion)
	}
	if _, ok := svc.Registry().Get("v2"); !ok {
		t.Fatal("v2 index must be retained after rollback")
	}
}

func TestRebuildRunsRecallWhenMissing(t *testing.T) {
	svc := newTestService(t)
	reb, err := svc.Rebuild(context.Background())
	if err != nil {
		t.Fatalf("rebuild should auto-run recall gate: %v", err)
	}
	if reb.ActiveVersion != "v2" || !reb.RecallGate.Pass {
		t.Fatalf("unexpected rebuild: active=%s gate=%+v", reb.ActiveVersion, reb.RecallGate)
	}
}

func TestMappingPersistsAndReconstructsVersions(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	svc1, err := New(ctx, Config{DataDir: dir, Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc1.RunRecall(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc1.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mapping.json")); err != nil {
		t.Fatalf("mapping.json missing: %v", err)
	}

	svc2, err := New(ctx, Config{DataDir: dir, Workers: 4})
	if err != nil {
		t.Fatalf("reopen service: %v", err)
	}
	ids := svc2.Registry().IDs()
	if len(ids) != 2 {
		t.Fatalf("reconstructed versions = %v; want [v1 v2]", ids)
	}
	if st := svc2.State(); st.ActiveVersion != "v2" {
		t.Fatalf("restored active = %q; want v2", st.ActiveVersion)
	}
	activeCount := 0
	for _, meta := range svc2.Registry().List() {
		if meta.Status == index.StatusActive {
			activeCount++
		}
		switch meta.VersionID {
		case "v2":
			if meta.Status != index.StatusActive {
				t.Fatalf("restored v2 status = %s; want active", meta.Status)
			}
		case "v1":
			if meta.Status != index.StatusRetained {
				t.Fatalf("restored v1 status = %s; want retained", meta.Status)
			}
		}
	}
	if activeCount != 1 {
		t.Fatalf("expected exactly one active index after restart, got %d", activeCount)
	}
	res, err := svc2.Search(ctx, "v2", "文档与版本映射 JSON", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 3 {
		t.Fatalf("restored v2 search hits = %d", len(res.Hits))
	}

	// Roll back to v1 and restart again: the mapping drives status restore.
	if _, err := svc2.Activate(ctx, "v1"); err != nil {
		t.Fatal(err)
	}
	svc3, err := New(ctx, Config{DataDir: dir, Workers: 4})
	if err != nil {
		t.Fatalf("reopen after rollback: %v", err)
	}
	if st := svc3.State(); st.ActiveVersion != "v1" {
		t.Fatalf("post-rollback restored active = %q; want v1", st.ActiveVersion)
	}
	for _, meta := range svc3.Registry().List() {
		want := index.StatusRetained
		if meta.VersionID == "v1" {
			want = index.StatusActive
		}
		if meta.Status != want {
			t.Fatalf("post-rollback %s status = %s; want %s", meta.VersionID, meta.Status, want)
		}
	}
}
