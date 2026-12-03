package recovery

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// archive 是落盘到 JSON 文件的留档结构。
type archive struct {
	Confirmations []Confirmation `json:"confirmations"`
	Executions    []Execution    `json:"executions"`
	Effects       []EffectRecord `json:"effects"`
}

// Store 负责人工确认、执行结果与效果记录的 JSON 文件留档。
type Store struct {
	mu   sync.Mutex
	path string
	data archive
}

// OpenStore 加载（或创建）JSON 留档文件。
func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read archive: %w", err)
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("parse archive: %w", err)
		}
	}
	return s, nil
}

func (s *Store) flushLocked() error {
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

// AddConfirmation 留档一条人工确认。
func (s *Store) AddConfirmation(c Confirmation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Confirmations = append(s.data.Confirmations, c)
	return s.flushLocked()
}

// AddExecution 留档一条执行结果。
func (s *Store) AddExecution(e Execution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Executions = append(s.data.Executions, e)
	return s.flushLocked()
}

// AddEffect 留档一条实际效果记录。
func (s *Store) AddEffect(e EffectRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Effects = append(s.data.Effects, e)
	return s.flushLocked()
}

// Archive 返回留档内容快照（只读副本）。
func (s *Store) Archive() archive {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := archive{
		Confirmations: append([]Confirmation(nil), s.data.Confirmations...),
		Executions:    append([]Execution(nil), s.data.Executions...),
		Effects:       append([]EffectRecord(nil), s.data.Effects...),
	}
	return out
}

// VerifiedActions 返回某错误码下被记录为 resolved 的动作（验证过的方案）。
func (s *Store) VerifiedActions(errorCode string) map[ActionKind]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	verified := map[ActionKind]bool{}
	for _, e := range s.data.Effects {
		if e.ErrorCode == errorCode && e.Effect == "resolved" {
			verified[e.Action] = true
		}
	}
	return verified
}

var idCounter struct {
	mu sync.Mutex
	n  int
}

// NewID 生成单调递增的短 ID。
func NewID(prefix string) string {
	idCounter.mu.Lock()
	defer idCounter.mu.Unlock()
	idCounter.n++
	return fmt.Sprintf("%s-%d-%04d", prefix, time.Now().Unix(), idCounter.n)
}
