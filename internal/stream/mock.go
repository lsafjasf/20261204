package stream

import "fmt"

// MockSource 是本地 mock：构造覆盖各分支的片段流，
// 包含正常调用、重复片段、乱序片段、半截调用与 Schema 错误。
type MockSource struct {
	assembler *Assembler
}

func NewMockSource(a *Assembler) *MockSource {
	return &MockSource{assembler: a}
}

// split 把完整参数切成若干片段。
func split(callID, batchID, tool, args string, n int) []Fragment {
	frags := make([]Fragment, 0, n)
	step := (len(args) + n - 1) / n
	for i := 0; i < n; i++ {
		start := i * step
		end := start + step
		if end > len(args) {
			end = len(args)
		}
		data := ""
		if start < len(args) {
			data = args[start:end]
		}
		frags = append(frags, Fragment{
			CallID:  callID,
			BatchID: batchID,
			Tool:    tool,
			Seq:     i,
			Total:   n,
			Data:    data,
			Final:   i == n-1,
		})
	}
	return frags
}

// RunBatch 回放一批 mock 片段流，返回每个片段的处理结果。
func (m *MockSource) RunBatch(batchID string) ([]IngestResult, error) {
	results := []IngestResult{}
	feed := func(frags ...Fragment) error {
		for _, f := range frags {
			r, err := m.assembler.Ingest(f)
			if err != nil {
				return err
			}
			results = append(results, r)
		}
		return nil
	}

	// 1. 正常调用：按序到达。
	normal := split(batchID+"-ok", batchID, "get_weather", `{"city":"上海","days":3}`, 3)
	if err := feed(normal...); err != nil {
		return nil, err
	}

	// 2. 重复片段：同一片段到达两次，第二次应被丢弃。
	dup := split(batchID+"-dup", batchID, "search_docs", `{"query":"golang","limit":5}`, 2)
	if err := feed(dup[0], dup[0], dup[1]); err != nil {
		return nil, err
	}

	// 3. 乱序片段：后发先至，缺口补齐后回放拼接。
	oos := split(batchID+"-oos", batchID, "create_ticket", `{"title":"宕机","urgent":true}`, 3)
	if err := feed(oos[1], oos[2], oos[0]); err != nil {
		return nil, err
	}

	// 4. 半截调用：流中断，随后显式断流进入隔离队列。
	half := split(batchID+"-half", batchID, "get_weather", `{"city":"北京","days":7}`, 3)
	if err := feed(half[0], half[1]); err != nil {
		return nil, err
	}
	if err := m.assembler.Interrupt(batchID+"-half", "上游连接中断，流未完结"); err != nil {
		return nil, err
	}

	// 5. Schema 错误：缺少必填字段，拼接完成后被校验拒绝。
	bad := split(batchID+"-bad", batchID, "create_ticket", `{"title":"缺字段"}`, 2)
	if err := feed(bad...); err != nil {
		return nil, err
	}

	return results, nil
}

// Summary 统计一批处理结果，便于演示与测试断言。
func Summary(results []IngestResult) string {
	counts := map[IngestResult]int{}
	for _, r := range results {
		counts[r]++
	}
	return fmt.Sprintf("buffered=%d reordered=%d duplicate=%d assembled=%d schema_error=%d",
		counts[ResultBuffered], counts[ResultReordered], counts[ResultDuplicate],
		counts[ResultAssembled], counts[ResultSchemaError])
}
