package stream

import (
	"fmt"
	"strings"
	"sync"
)

// callBuffer 是单个调用在内存中的按序拼接缓冲。
type callBuffer struct {
	rec      Record
	next     int      // 下一个期望的 seq
	chunks   []string // 已按序接收的数据
	received map[int]bool
	done     bool
}

// Assembler 缓存流式片段，拼接完整并校验后才放行执行。
type Assembler struct {
	mu       sync.Mutex
	buffers  map[string]*callBuffer
	schemas  *SchemaRegistry
	reorder  *ReorderStore
	isolate  *IsolationQueue
	registry *Registry
}

func NewAssembler(schemas *SchemaRegistry, reorder *ReorderStore, isolate *IsolationQueue, registry *Registry) *Assembler {
	return &Assembler{
		buffers:  map[string]*callBuffer{},
		schemas:  schemas,
		reorder:  reorder,
		isolate:  isolate,
		registry: registry,
	}
}

// Ingest 接收一个片段，按重复/乱序/按序分别处理。
func (a *Assembler) Ingest(frag Fragment) (IngestResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	buf, ok := a.buffers[frag.CallID]
	if !ok {
		buf = &callBuffer{
			rec: Record{
				CallID:  frag.CallID,
				BatchID: frag.BatchID,
				Tool:    frag.Tool,
				Status:  StatusAssembling,
				Total:   frag.Total,
			},
			received: map[int]bool{},
		}
		a.buffers[frag.CallID] = buf
		a.registry.Upsert(buf.rec)
	}
	if buf.done {
		buf.rec.Duplicates++
		a.registry.Upsert(buf.rec)
		return ResultDuplicate, nil
	}
	if frag.Seq < buf.next || buf.received[frag.Seq] {
		buf.rec.Duplicates++
		a.registry.Upsert(buf.rec)
		return ResultDuplicate, nil
	}
	if frag.Seq > buf.next {
		stored, err := a.reorder.Put(frag)
		if err != nil {
			return 0, err
		}
		if !stored {
			buf.rec.Duplicates++
			a.registry.Upsert(buf.rec)
			return ResultDuplicate, nil
		}
		buf.rec.Reordered++
		a.registry.Upsert(buf.rec)
		return ResultReordered, nil
	}
	return a.acceptLocked(buf, frag)
}

// acceptLocked 接收按序片段，并回放乱序暂存中可衔接的后续片段。
func (a *Assembler) acceptLocked(buf *callBuffer, frag Fragment) (IngestResult, error) {
	for {
		buf.received[frag.Seq] = true
		buf.chunks = append(buf.chunks, frag.Data)
		buf.next = frag.Seq + 1
		buf.rec.Received = buf.next

		if buf.next >= buf.rec.Total || frag.Final {
			return a.finishLocked(buf)
		}
		next, ok, err := a.reorder.Take(buf.rec.CallID, buf.next)
		if err != nil {
			return 0, err
		}
		if !ok {
			a.registry.Upsert(buf.rec)
			return ResultBuffered, nil
		}
		frag = next
	}
}

// finishLocked 在片段齐全后拼接完整结构并做 Schema 校验。
func (a *Assembler) finishLocked(buf *callBuffer) (IngestResult, error) {
	buf.done = true
	delete(a.buffers, buf.rec.CallID)
	if err := a.reorder.Drop(buf.rec.CallID); err != nil {
		return 0, err
	}
	joined := strings.Join(buf.chunks, "")
	if err := a.schemas.Validate(buf.rec.Tool, joined); err != nil {
		buf.rec.Status = StatusSchemaError
		buf.rec.Detail = err.Error()
		a.registry.Upsert(buf.rec)
		return ResultSchemaError, nil
	}
	buf.rec.Status = StatusPending
	buf.rec.Detail = ""
	a.registry.Upsert(buf.rec)
	a.registry.EnqueuePending(buf.rec.CallID, joined)
	return ResultAssembled, nil
}

// Interrupt 处理断流：半截调用进入隔离队列，绝不执行半成品。
func (a *Assembler) Interrupt(callID, reason string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.isolateLocked(callID, reason)
}

// InterruptBatch 将某批次下所有拼接中的调用全部隔离。
func (a *Assembler) InterruptBatch(batchID, reason string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, buf := range a.buffers {
		if buf.rec.BatchID == batchID {
			if err := a.isolateLocked(id, reason); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *Assembler) isolateLocked(callID, reason string) error {
	buf, ok := a.buffers[callID]
	if !ok {
		return fmt.Errorf("调用 %q 不在拼接中，无需隔离", callID)
	}
	delete(a.buffers, callID)
	buf.rec.Status = StatusIsolated
	buf.rec.Detail = reason
	frags := make([]Fragment, 0, len(buf.chunks))
	for seq := range buf.received {
		frags = append(frags, Fragment{
			CallID:  buf.rec.CallID,
			BatchID: buf.rec.BatchID,
			Tool:    buf.rec.Tool,
			Seq:     seq,
			Total:   buf.rec.Total,
			Data:    buf.chunks[seq],
		})
	}
	if err := a.isolate.Add(IsolatedCall{Record: buf.rec, Received: frags, Reason: reason}); err != nil {
		return err
	}
	if err := a.reorder.Drop(callID); err != nil {
		return err
	}
	a.registry.Upsert(buf.rec)
	return nil
}
