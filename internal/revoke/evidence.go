package revoke

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ChainDocument 是 evidence-chain.json 的持久化结构。
type ChainDocument struct {
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
	Events    []Event   `json:"events"`
}

// EvidenceStore 管理哈希证据链的内存追加与 JSON 持久化。
type EvidenceStore struct {
	mu    sync.Mutex
	path  string
	clock Clock
	doc   ChainDocument
}

// NewEvidenceStore 打开目录并加载已有 evidence-chain.json。
func NewEvidenceStore(dir string, clock Clock) (*EvidenceStore, error) {
	if clock == nil {
		clock = SystemClock{}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create evidence dir %q: %w", dir, err)
	}
	path := filepath.Join(dir, "evidence-chain.json")
	store := &EvidenceStore{
		path:  path,
		clock: clock,
		doc:   ChainDocument{Version: 1, Events: []Event{}},
	}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &store.doc); err != nil {
			return nil, fmt.Errorf("parse evidence file %s: %w", path, err)
		}
		if store.doc.Events == nil {
			store.doc.Events = []Event{}
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read evidence file %s: %w", path, err)
	}
	return store, nil
}

// Path 返回证据链文件路径。
func (s *EvidenceStore) Path() string { return s.path }

// Append 追加一个链式事件，计算序号与哈希并原子落盘。
func (s *EvidenceStore) Append(typ, actor string, details map[string]any) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, prev := ChainHead(s.doc.Events)
	evt := Event{
		Seq:      int64(len(s.doc.Events) + 1),
		ID:       NewID("EVT"),
		At:       s.clock.Now(),
		Type:     typ,
		Actor:    actor,
		Details:  details,
		PrevHash: prev,
	}
	evt.Hash = evt.ComputeHash()
	s.doc.Events = append(s.doc.Events, evt)
	s.doc.UpdatedAt = s.clock.Now()
	raw, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return Event{}, fmt.Errorf("marshal evidence chain: %w", err)
	}
	if err := atomicWriteJSON(s.path, raw); err != nil {
		// 落盘失败时回滚内存节点，避免内存链与文件链分叉。
		s.doc.Events = s.doc.Events[:len(s.doc.Events)-1]
		return Event{}, err
	}
	return evt, nil
}

// Events 返回链上事件的深拷贝。
func (s *EvidenceStore) Events() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]Event, len(s.doc.Events))
	copy(cp, s.doc.Events)
	return cp
}

// Head 返回链尾序号与哈希。
func (s *EvidenceStore) Head() (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ChainHead(s.doc.Events)
}

// Verify 校验整条链；失败时包装 ErrChainTampered。
func (s *EvidenceStore) Verify() error {
	s.mu.Lock()
	events := make([]Event, len(s.doc.Events))
	copy(events, s.doc.Events)
	s.mu.Unlock()
	if err := VerifyChain(events); err != nil {
		return fmt.Errorf("%w: %v", ErrChainTampered, err)
	}
	return nil
}
