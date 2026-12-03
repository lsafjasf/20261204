package embedding

import (
	"context"
	"testing"

	"embedding-migration/internal/corpus"
	"embedding-migration/internal/vec"
)

func TestMockProfilesShapeAndDeterminism(t *testing.T) {
	c := corpus.Build()
	oldP, newP := OldProfile(), NewProfile()
	if oldP.Dim == newP.Dim {
		t.Fatal("old/new profiles must differ in dimension")
	}
	if oldP.Normalization != NormNone || newP.Normalization != NormL2 {
		t.Fatalf("unexpected normalization profiles: %s / %s", oldP.Normalization, newP.Normalization)
	}
	oldM := NewMock(oldP, c.Topics)
	newM := NewMock(newP, c.Topics)
	ctx := context.Background()
	texts := []string{"向量数据库｜HNSW 图索引｜多层图构建 案例1", "完全无关的随机文本 zzz"}
	oldVecs, err := oldM.Embed(ctx, texts)
	if err != nil {
		t.Fatal(err)
	}
	newVecs, err := newM.Embed(ctx, texts)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range oldVecs {
		if len(v) != oldP.Dim {
			t.Fatalf("old vec %d dim=%d want %d", i, len(v), oldP.Dim)
		}
	}
	for i, v := range newVecs {
		if len(v) != newP.Dim {
			t.Fatalf("new vec %d dim=%d want %d", i, len(v), newP.Dim)
		}
		if n := vec.Norm(v); abs(n-1) > 1e-9 {
			t.Fatalf("l2 profile vector %d norm=%.6f want 1", i, n)
		}
	}
	// Deterministic across calls and instances with the same seed.
	again, _ := NewMock(newP, c.Topics).Embed(ctx, []string{texts[0]})
	for i := range newVecs[0] {
		if newVecs[0][i] != again[0][i] {
			t.Fatal("mock embedding is not deterministic across instances")
		}
	}
	// Semantic siblings are closer than unrelated text under the new model.
	siblings := []string{
		"向量数据库｜HNSW 图索引｜邻接表剪枝 案例1",
		"向量数据库｜HNSW 图索引｜邻接表剪枝 案例2",
	}
	unrelated := "Go 标准库编排｜net/http 路由｜方法路由 案例1"
	vs, _ := newM.Embed(ctx, append(siblings, unrelated))
	simSib, _ := vec.Cosine(vs[0], vs[1])
	simOther, _ := vec.Cosine(vs[0], vs[2])
	if simSib <= simOther {
		t.Fatalf("sibling sim %.4f should exceed unrelated sim %.4f", simSib, simOther)
	}
}

func TestEmbedParallelOrderAndMatch(t *testing.T) {
	c := corpus.Build()
	m := NewMock(NewProfile(), c.Topics)
	texts := []string{"召回评估｜Recall@K 指标｜TopK 命中 案例1", "JSON 持久化｜文档版本映射｜映射结构 案例2", "索引隔离｜版本索引注册表｜按版本取用 案例3"}
	sequential, err := m.Embed(context.Background(), texts)
	if err != nil {
		t.Fatal(err)
	}
	parallel, err := EmbedParallel(context.Background(), m, texts, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(parallel) != len(texts) {
		t.Fatalf("parallel output len=%d want %d", len(parallel), len(texts))
	}
	for i := range texts {
		for j := range sequential[i] {
			if sequential[i][j] != parallel[i][j] {
				t.Fatalf("parallel output order/value mismatch at text %d dim %d", i, j)
			}
		}
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
