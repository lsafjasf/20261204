package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// store 将批次与调用链（含父子关系、重试与对冲记录）持久化到 JSON 文件。
type store struct {
	mu   sync.Mutex
	path string
	data storeFile
}

type storeFile struct {
	Batches []*Batch `json:"batches"`
}

func openStore(path string) (*store, error) {
	s := &store{path: path}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *store) saveBatch(b *Batch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Batches = append([]*Batch{b}, s.data.Batches...)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *store) batches() []*Batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Batch, len(s.data.Batches))
	copy(out, s.data.Batches)
	return out
}

func (s *store) batch(id string) *Batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.data.Batches {
		if b.BatchID == id {
			return b
		}
	}
	return nil
}

func (s *store) trace(batchID, traceID string) (*Batch, *Trace) {
	b := s.batch(batchID)
	if b == nil {
		return nil, nil
	}
	for _, tr := range b.Traces {
		if tr.TraceID == traceID {
			return b, tr
		}
	}
	return b, nil
}
