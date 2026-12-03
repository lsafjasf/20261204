package stream

import (
	"path/filepath"
	"testing"
)

func newFixture(t *testing.T) (*Assembler, *Registry, *ReorderStore, *IsolationQueue) {
	t.Helper()
	dir := t.TempDir()
	reorder, err := OpenReorderStore(filepath.Join(dir, "reorder.json"))
	if err != nil {
		t.Fatal(err)
	}
	isolate, err := OpenIsolationQueue(filepath.Join(dir, "isolation.json"))
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	assembler := NewAssembler(NewSchemaRegistry(DefaultSchemas()), reorder, isolate, registry)
	return assembler, registry, reorder, isolate
}

func fragsOf(callID, tool, args string, n int) []Fragment {
	return split(callID, "batch-t", tool, args, n)
}

func TestInOrderAssembly(t *testing.T) {
	a, reg, _, _ := newFixture(t)
	frags := fragsOf("c1", "get_weather", `{"city":"上海","days":3}`, 3)
	var last IngestResult
	for _, f := range frags {
		r, err := a.Ingest(f)
		if err != nil {
			t.Fatal(err)
		}
		last = r
	}
	if last != ResultAssembled {
		t.Fatalf("期望 assembled，得到 %s", last)
	}
	pending := reg.Pending()
	if len(pending) != 1 || pending[0].Args != `{"city":"上海","days":3}` {
		t.Fatalf("待执行队列内容不符: %+v", pending)
	}
}

func TestDuplicateFragmentDropped(t *testing.T) {
	a, reg, _, _ := newFixture(t)
	frags := fragsOf("c2", "search_docs", `{"query":"go","limit":5}`, 2)
	mustIngest(t, a, frags[0])
	if r := mustIngest(t, a, frags[0]); r != ResultDuplicate {
		t.Fatalf("重复片段应返回 duplicate，得到 %s", r)
	}
	if r := mustIngest(t, a, frags[1]); r != ResultAssembled {
		t.Fatalf("得到 %s", r)
	}
	rec := findRecord(t, reg, "c2")
	if rec.Duplicates != 1 {
		t.Fatalf("重复计数应为 1，得到 %d", rec.Duplicates)
	}
}

func TestOutOfOrderReassembled(t *testing.T) {
	a, reg, reorder, _ := newFixture(t)
	frags := fragsOf("c3", "create_ticket", `{"title":"宕机","urgent":true}`, 3)
	if r := mustIngest(t, a, frags[1]); r != ResultReordered {
		t.Fatalf("乱序片段应暂存，得到 %s", r)
	}
	if r := mustIngest(t, a, frags[2]); r != ResultReordered {
		t.Fatalf("乱序片段应暂存，得到 %s", r)
	}
	if got := len(reg.Pending()); got != 0 {
		t.Fatalf("缺口未补齐前不得放行，待执行数 %d", got)
	}
	if r := mustIngest(t, a, frags[0]); r != ResultAssembled {
		t.Fatalf("补齐缺口后应拼接完成，得到 %s", r)
	}
	pending := reg.Pending()
	if len(pending) != 1 || pending[0].Args != `{"title":"宕机","urgent":true}` {
		t.Fatalf("拼接结果不符: %+v", pending)
	}
	if bucket, ok := reorder.files.get("c3"); ok && len(bucket) > 0 {
		t.Fatalf("拼接完成后乱序暂存应清空: %+v", bucket)
	}
}

func TestInterruptIsolatesHalfCall(t *testing.T) {
	a, reg, _, isolate := newFixture(t)
	frags := fragsOf("c4", "get_weather", `{"city":"北京"}`, 3)
	mustIngest(t, a, frags[0])
	mustIngest(t, a, frags[1])
	if err := a.Interrupt("c4", "连接中断"); err != nil {
		t.Fatal(err)
	}
	if got := len(reg.Pending()); got != 0 {
		t.Fatalf("半截调用不得进入待执行，待执行数 %d", got)
	}
	isolated := isolate.List()
	if len(isolated) != 1 || isolated[0].Record.CallID != "c4" {
		t.Fatalf("隔离队列内容不符: %+v", isolated)
	}
	if rec := findRecord(t, reg, "c4"); rec.Status != StatusIsolated {
		t.Fatalf("状态应为 isolated，得到 %s", rec.Status)
	}
}

func TestSchemaMismatchRejected(t *testing.T) {
	a, reg, _, _ := newFixture(t)
	frags := fragsOf("c5", "create_ticket", `{"title":"缺字段"}`, 2)
	var last IngestResult
	for _, f := range frags {
		last = mustIngest(t, a, f)
	}
	if last != ResultSchemaError {
		t.Fatalf("应返回 schema_error，得到 %s", last)
	}
	if got := len(reg.Pending()); got != 0 {
		t.Fatalf("Schema 不匹配不得执行，待执行数 %d", got)
	}
	if rec := findRecord(t, reg, "c5"); rec.Status != StatusSchemaError {
		t.Fatalf("状态应为 schema_error，得到 %s", rec.Status)
	}
}

func TestCancelReleasesPending(t *testing.T) {
	a, reg, _, _ := newFixture(t)
	for _, f := range fragsOf("c6", "get_weather", `{"city":"广州"}`, 2) {
		mustIngest(t, a, f)
	}
	if got := len(reg.Pending()); got != 1 {
		t.Fatalf("应有 1 个待执行，得到 %d", got)
	}
	if !reg.Cancel("c6") {
		t.Fatal("取消应成功")
	}
	if got := len(reg.Pending()); got != 0 {
		t.Fatalf("取消后待执行应释放，得到 %d", got)
	}
	if rec := findRecord(t, reg, "c6"); rec.Status != StatusCancelled {
		t.Fatalf("状态应为 cancelled，得到 %s", rec.Status)
	}
}

func TestBatchesGrouped(t *testing.T) {
	a, reg, _, _ := newFixture(t)
	for _, f := range fragsOf("b1-c", "get_weather", `{"city":"深圳"}`, 1) {
		f.BatchID = "batch-1"
		mustIngest(t, a, f)
	}
	for _, f := range fragsOf("b2-c", "get_weather", `{"city":"杭州"}`, 1) {
		f.BatchID = "batch-2"
		mustIngest(t, a, f)
	}
	batches := reg.Batches()
	if len(batches) != 2 || batches[0].BatchID != "batch-1" || batches[1].BatchID != "batch-2" {
		t.Fatalf("批次分组不符: %+v", batches)
	}
}

func TestIsolationPersistedToJSON(t *testing.T) {
	dir := t.TempDir()
	reorder, _ := OpenReorderStore(filepath.Join(dir, "reorder.json"))
	isolate, _ := OpenIsolationQueue(filepath.Join(dir, "isolation.json"))
	registry := NewRegistry()
	a := NewAssembler(NewSchemaRegistry(DefaultSchemas()), reorder, isolate, registry)
	frags := fragsOf("c7", "get_weather", `{"city":"南京"}`, 3)
	mustIngest(t, a, frags[0])
	if err := a.Interrupt("c7", "断流"); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenIsolationQueue(filepath.Join(dir, "isolation.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.List(); len(got) != 1 || got[0].Reason != "断流" {
		t.Fatalf("隔离队列未持久化: %+v", got)
	}
}

func TestMockBatchCoversAllBranches(t *testing.T) {
	a, reg, _, isolate := newFixture(t)
	mock := NewMockSource(a)
	results, err := mock.RunBatch("batch-m")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[IngestResult]int{}
	for _, r := range results {
		counts[r]++
	}
	for _, want := range []IngestResult{ResultBuffered, ResultReordered, ResultDuplicate, ResultAssembled, ResultSchemaError} {
		if counts[want] == 0 {
			t.Fatalf("mock 未覆盖分支 %s", want)
		}
	}
	if got := len(isolate.List()); got != 1 {
		t.Fatalf("mock 应产生 1 个隔离调用，得到 %d", got)
	}
	if got := len(reg.Pending()); got != 3 {
		t.Fatalf("mock 应产生 3 个待执行，得到 %d", got)
	}
}

func mustIngest(t *testing.T, a *Assembler, f Fragment) IngestResult {
	t.Helper()
	r, err := a.Ingest(f)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func findRecord(t *testing.T, reg *Registry, callID string) Record {
	t.Helper()
	for _, b := range reg.Batches() {
		for _, rec := range b.Records {
			if rec.CallID == callID {
				return rec
			}
		}
	}
	t.Fatalf("记录 %s 不存在", callID)
	return Record{}
}
