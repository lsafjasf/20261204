package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 参与者状态：waiting -> completed / cancelled
const (
	StateWaiting   = "waiting"
	StateCompleted = "completed"
	StateCancelled = "cancelled"
)

// ParticipantRecord 记录合并请求中某个参与者的状态。
type ParticipantRecord struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// MergedRequest 记录一次合并请求：合并来源、参与者状态、取消与结果。
type MergedRequest struct {
	Key          Key                 `json:"key"`
	MergeSource  string              `json:"merge_source"`
	Participants []ParticipantRecord `json:"participants"`
	Result       string              `json:"result,omitempty"`
	StartedAt    time.Time           `json:"started_at"`
	FinishedAt   *time.Time          `json:"finished_at,omitempty"`
}

type persistedState struct {
	Requests []*MergedRequest `json:"requests"`
}

// Store 把合并请求历史（含参与者取消与合并来源）保存到 JSON 文件。
type Store struct {
	mu   sync.Mutex
	path string
	data persistedState
	open map[Key]*MergedRequest
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, open: make(map[Key]*MergedRequest)}
	raw, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if s.data.Requests == nil {
		s.data.Requests = []*MergedRequest{}
	}
	return s, nil
}

// RecordStart 记录一个新合并组，首个参与者即合并来源。
func (s *Store) RecordStart(key Key, sourceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req := &MergedRequest{
		Key:         key,
		MergeSource: sourceID,
		Participants: []ParticipantRecord{
			{ID: sourceID, State: StateWaiting},
		},
		StartedAt: time.Now(),
	}
	s.data.Requests = append(s.data.Requests, req)
	s.open[key] = req
	s.saveLocked()
}

// RecordJoin 记录一个参与者加入已有合并组。
func (s *Store) RecordJoin(key Key, participantID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req := s.open[key]
	if req == nil {
		return
	}
	req.Participants = append(req.Participants, ParticipantRecord{ID: participantID, State: StateWaiting})
	s.saveLocked()
}

// RecordCancel 记录参与者取消；不影响其他参与者。
func (s *Store) RecordCancel(key Key, participantID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req := s.open[key]
	if req == nil {
		return
	}
	for i := range req.Participants {
		if req.Participants[i].ID == participantID && req.Participants[i].State == StateWaiting {
			req.Participants[i].State = StateCancelled
		}
	}
	s.saveLocked()
}

// RecordFinish 记录合并组完成，未取消的参与者标记为 completed。
func (s *Store) RecordFinish(key Key, result string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req := s.open[key]
	if req == nil {
		return
	}
	now := time.Now()
	req.FinishedAt = &now
	req.Result = result
	for i := range req.Participants {
		if req.Participants[i].State == StateWaiting {
			req.Participants[i].State = StateCompleted
		}
	}
	delete(s.open, key)
	s.saveLocked()
}

// History 返回已持久化的合并请求历史副本。
func (s *Store) History() []*MergedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*MergedRequest, len(s.data.Requests))
	copy(out, s.data.Requests)
	return out
}

func (s *Store) saveLocked() {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.path), 0o755)
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, s.path)
}
