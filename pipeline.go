package main

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"sync"
	"time"
)

// runner 执行模拟的模型调用链：request -> retrieval -> tool -> response，
// 全程使用统一 Trace ID 关联各阶段的耗时与错误。
type runner struct {
	summ mockSummarizer
}

func (r *runner) runBatch(items []string) *Batch {
	batch := &Batch{BatchID: newID("batch"), Start: time.Now()}
	for _, item := range items {
		batch.Traces = append(batch.Traces, r.runTrace(batch.BatchID, item))
	}
	batch.Duration = time.Since(batch.Start).Milliseconds()
	return batch
}

func (r *runner) runTrace(batchID, item string) *Trace {
	seed := int64(fnvHash(item))
	rng := rand.New(rand.NewSource(seed))

	tr := &Trace{
		TraceID: newID("trace"),
		BatchID: batchID,
		Item:    item,
		Start:   time.Now(),
		Status:  "ok",
	}
	summary, hash := r.summ.Summarize(item)

	// 根 span：请求阶段，携带敏感提示词的摘要与哈希。
	root := r.beginSpan(tr, "", PhaseRequest, KindPrimary, 1, "model.request")
	root.PromptSummary, root.PromptHash = summary, hash
	r.endSpan(root, "ok", "")

	// 检索阶段：失败时重试，重试 span 作为失败 span 的子节点。
	retrievalOK := r.runWithRetry(tr, root, PhaseRetrieval, "retrieval.query", rng)

	// 工具阶段：对冲请求，两个并发 attempt 互为兄弟并互相登记。
	toolOK := false
	if retrievalOK {
		toolOK = r.runHedged(tr, root, "tool.invoke", rng)
	}

	// 响应阶段。
	if retrievalOK && toolOK {
		resp := r.beginSpan(tr, root.SpanID, PhaseResponse, KindPrimary, 1, "model.response")
		r.sleep(rng, 8, 20)
		if rng.Intn(10) == 0 {
			r.endSpan(resp, "error", "response generation failed")
			tr.Status = "error"
		} else {
			r.endSpan(resp, "ok", "")
			tr.Answer = fmt.Sprintf("answer for %q (hash %.8s)", summary, hash)
		}
	} else {
		tr.Status = "error"
	}

	tr.Duration = time.Since(tr.Start).Milliseconds()
	return tr
}

// runWithRetry 执行一个阶段，失败时以子 span 形式重试，保留父子关系。
func (r *runner) runWithRetry(tr *Trace, parent *Span, phase Phase, name string, rng *rand.Rand) bool {
	prev := parent
	for attempt := 1; attempt <= 3; attempt++ {
		kind := KindPrimary
		if attempt > 1 {
			kind = KindRetry
		}
		sp := r.beginSpan(tr, prev.SpanID, phase, kind, attempt, fmt.Sprintf("%s#%d", name, attempt))
		if kind == KindRetry {
			sp.RetryOf = prev.SpanID
		}
		r.sleep(rng, 5, 15)
		// 前两次有一定概率失败以演示重试链。
		if attempt < 3 && rng.Intn(3) == 0 {
			r.endSpan(sp, "error", fmt.Sprintf("%s attempt %d failed", name, attempt))
			prev = sp
			continue
		}
		r.endSpan(sp, "ok", "")
		return true
	}
	return false
}

// runHedged 发起对冲请求：两个并发子 span，先到者胜出。
func (r *runner) runHedged(tr *Trace, parent *Span, name string, rng *rand.Rand) bool {
	toolParent := r.beginSpan(tr, parent.SpanID, PhaseTool, KindPrimary, 1, name)

	var mu sync.Mutex
	spans := make([]*Span, 2)
	done := make(chan int, 2)
	for i := 0; i < 2; i++ {
		sp := r.beginSpan(tr, toolParent.SpanID, PhaseTool, KindHedge, i+1, fmt.Sprintf("%s.hedge#%d", name, i+1))
		spans[i] = sp
		go func(idx int, latency int) {
			time.Sleep(time.Duration(latency) * time.Millisecond)
			done <- idx
		}(i, 5+rng.Intn(25))
	}
	winner := <-done
	loser := 1 - winner
	mu.Lock()
	r.endSpan(spans[winner], "ok", "")
	r.endSpan(spans[loser], "ok", "")
	spans[loser].Note = "hedged: superseded by sibling"
	mu.Unlock()
	spans[0].HedgedWith = []string{spans[1].SpanID}
	spans[1].HedgedWith = []string{spans[0].SpanID}

	r.endSpan(toolParent, "ok", "")
	return true
}

func (r *runner) beginSpan(tr *Trace, parentID string, phase Phase, kind SpanKind, attempt int, name string) *Span {
	sp := &Span{
		SpanID:   newID("span"),
		ParentID: parentID,
		TraceID:  tr.TraceID,
		BatchID:  tr.BatchID,
		Phase:    phase,
		Kind:     kind,
		Attempt:  attempt,
		Name:     name,
		Start:    time.Now(),
	}
	tr.Spans = append(tr.Spans, sp)
	return sp
}

func (r *runner) endSpan(sp *Span, status, errMsg string) {
	sp.Duration = time.Since(sp.Start).Milliseconds()
	sp.Status = status
	sp.Error = errMsg
}

func (r *runner) sleep(rng *rand.Rand, min, max int) {
	time.Sleep(time.Duration(min+rng.Intn(max-min+1)) * time.Millisecond)
}

func fnvHash(s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64()
}
