package engine

import (
	"fmt"

	"agentcancel/internal/store"
)

// Reconcile 把一条待对账记录标记为已解决，并更新检查点中的待对账数量。
func (e *Engine) Reconcile(id, note string) error {
	records, err := e.recStore.List()
	if err != nil {
		return err
	}

	var found *store.ReconciliationRecord
	for i := range records {
		if records[i].ID == id {
			found = &records[i]
			break
		}
	}
	if found == nil {
		return fmt.Errorf("%w: %s", store.ErrNotFound, id)
	}

	now := e.now()
	found.State = store.ReconcileResolved
	found.Note = note
	found.ResolvedAt = &now
	if err := e.recStore.Update(*found); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	kept := e.pendingRecon[:0]
	for _, rid := range e.pendingRecon {
		if rid != id {
			kept = append(kept, rid)
		}
	}
	e.pendingRecon = kept
	if e.cp != nil {
		e.cp.PendingReconciliation = len(kept)
		return e.persistLocked()
	}
	return nil
}

// PendingReconciliations 返回待对账记录 ID。
func (e *Engine) PendingReconciliations() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.pendingRecon...)
}

// ReconciliationRecords 直接读取对账 JSON 文件。
func (e *Engine) ReconciliationRecords() ([]store.ReconciliationRecord, error) {
	return e.recStore.List()
}

// IrreversibleCalls 直接读取不可逆调用 JSON 文件。
func (e *Engine) IrreversibleCalls() ([]store.IrreversibleCallRecord, error) {
	return e.callStore.List()
}
