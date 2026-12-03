package stream

import (
	"sort"
	"sync"
)

// PendingCall 是校验通过、等待执行的完整调用。
type PendingCall struct {
	CallID string `json:"call_id"`
	Args   string `json:"args"`
}

// Registry 维护调用状态记录与待执行队列，支撑取消释放与状态页展示。
type Registry struct {
	mu      sync.Mutex
	records map[string]Record
	pending map[string]PendingCall
	order   []string
}

func NewRegistry() *Registry {
	return &Registry{
		records: map[string]Record{},
		pending: map[string]PendingCall{},
	}
}

// Upsert 写入或更新一条调用记录。
func (r *Registry) Upsert(rec Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.records[rec.CallID]; !ok {
		r.order = append(r.order, rec.CallID)
	}
	r.records[rec.CallID] = rec
}

// EnqueuePending 将校验通过的调用放入待执行队列。
func (r *Registry) EnqueuePending(callID, args string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pending[callID] = PendingCall{CallID: callID, Args: args}
}

// Dequeue 取出并标记执行一个待执行调用。
func (r *Registry) Dequeue(callID string) (PendingCall, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	call, ok := r.pending[callID]
	if !ok {
		return PendingCall{}, false
	}
	delete(r.pending, callID)
	rec := r.records[callID]
	rec.Status = StatusExecuted
	r.records[callID] = rec
	return call, true
}

// Cancel 取消并释放一个待执行调用；拼接中的调用由 Assembler 负责隔离。
func (r *Registry) Cancel(callID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[callID]
	if !ok {
		return false
	}
	delete(r.pending, callID)
	if rec.Status == StatusPending || rec.Status == StatusAssembling {
		rec.Status = StatusCancelled
		rec.Detail = "已取消，待执行调用已释放"
		r.records[callID] = rec
	}
	return true
}

// CancelBatch 取消并释放某批次下全部待执行调用，返回释放数量。
func (r *Registry) CancelBatch(batchID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	released := 0
	for id, rec := range r.records {
		if rec.BatchID != batchID {
			continue
		}
		if _, ok := r.pending[id]; ok {
			delete(r.pending, id)
			released++
		}
		if rec.Status == StatusPending || rec.Status == StatusAssembling {
			rec.Status = StatusCancelled
			rec.Detail = "批次取消，待执行调用已释放"
			r.records[id] = rec
		}
	}
	return released
}

// Pending 返回当前待执行调用快照。
func (r *Registry) Pending() []PendingCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]PendingCall, 0, len(r.pending))
	for _, call := range r.pending {
		out = append(out, call)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CallID < out[j].CallID })
	return out
}

// Batch 是一组按批次聚合的接口记录，用于状态页展示。
type Batch struct {
	BatchID string   `json:"batch_id"`
	Records []Record `json:"records"`
}

// Batches 按批次分组返回全部接口记录。
func (r *Registry) Batches() []Batch {
	r.mu.Lock()
	defer r.mu.Unlock()
	byBatch := map[string][]Record{}
	batchOrder := []string{}
	for _, id := range r.order {
		rec := r.records[id]
		if _, ok := byBatch[rec.BatchID]; !ok {
			batchOrder = append(batchOrder, rec.BatchID)
		}
		byBatch[rec.BatchID] = append(byBatch[rec.BatchID], rec)
	}
	out := make([]Batch, 0, len(batchOrder))
	for _, batchID := range batchOrder {
		out = append(out, Batch{BatchID: batchID, Records: byBatch[batchID]})
	}
	return out
}
