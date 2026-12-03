package escalation

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DuplicateReasonRecord 记录一次“重复申请合并后保留的新理由”。
type DuplicateReasonRecord struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	RequestID  string    `json:"request_id"`
	DedupKey   string    `json:"dedup_key"`
	TaskID     string    `json:"task_id"`
	AgentID    string    `json:"agent_id"`
	ActionID   string    `json:"action_id"`
	Scope      Scope     `json:"scope"`
	MergeCount int       `json:"merge_count"`
	NewReason  string    `json:"new_reason"`
	Source     string    `json:"source"`
}

// GrantRevocation 是单条授权的回收结果。
type GrantRevocation struct {
	GrantID  string    `json:"grant_id"`
	TaskID   string    `json:"task_id"`
	ActionID string    `json:"action_id"`
	Scope    Scope     `json:"scope"`
	Status   string    `json:"status"`
	At       time.Time `json:"at"`
	Detail   string    `json:"detail,omitempty"`
}

// RevocationRecord 记录一次权限回收（任务结束或 TTL 到期）的完整结果。
type RevocationRecord struct {
	ID           string            `json:"id"`
	At           time.Time         `json:"at"`
	TaskID       string            `json:"task_id"`
	Trigger      string            `json:"trigger"`
	Reason       string            `json:"reason"`
	Result       string            `json:"result"`
	RevokedCount int               `json:"revoked_count"`
	ExpiredCount int               `json:"expired_count"`
	FailedCount  int               `json:"failed_count"`
	Grants       []GrantRevocation `json:"grants"`
}

// AuditDocument 是写入 JSON 文件的完整审计文档。
type AuditDocument struct {
	Version          int                     `json:"version"`
	UpdatedAt        time.Time               `json:"updated_at"`
	DuplicateReasons []DuplicateReasonRecord `json:"duplicate_reasons"`
	Revocations      []RevocationRecord      `json:"revocations"`
}

// AuditStore 把重复理由与回收结果持久化到同一个 JSON 文件。
// 写入采用临时文件 + 原子 rename，避免进程中断留下半份 JSON。
type AuditStore struct {
	mu   sync.Mutex
	path string
	doc  AuditDocument
}

// NewAuditStore 打开（必要时创建）目录并加载已有 audit.json。
func NewAuditStore(dir string) (*AuditStore, error) {
	if dir == "" {
		dir = "data"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create audit dir %q: %w", dir, err)
	}
	path := filepath.Join(dir, "audit.json")
	store := &AuditStore{
		path: path,
		doc: AuditDocument{
			Version:          1,
			DuplicateReasons: []DuplicateReasonRecord{},
			Revocations:      []RevocationRecord{},
		},
	}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &store.doc); err != nil {
			return nil, fmt.Errorf("parse audit file %s: %w", path, err)
		}
		if store.doc.DuplicateReasons == nil {
			store.doc.DuplicateReasons = []DuplicateReasonRecord{}
		}
		if store.doc.Revocations == nil {
			store.doc.Revocations = []RevocationRecord{}
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read audit file %s: %w", path, err)
	}
	return store, nil
}

// Path 返回 JSON 审计文件的绝对/相对路径。
func (s *AuditStore) Path() string { return s.path }

// AddDuplicateReason 追加一条重复申请保留理由并落盘。
func (s *AuditStore) AddDuplicateReason(rec DuplicateReasonRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.doc.DuplicateReasons = append(s.doc.DuplicateReasons, rec)
	return s.persistLocked()
}

// AddRevocation 追加一条权限回收结果并落盘。
func (s *AuditStore) AddRevocation(rec RevocationRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.doc.Revocations = append(s.doc.Revocations, rec)
	return s.persistLocked()
}

// Snapshot 返回审计文档的深拷贝，供 HTTP 读取。
func (s *AuditStore) Snapshot() AuditDocument {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cp AuditDocument
	raw, _ := json.Marshal(s.doc)
	_ = json.Unmarshal(raw, &cp)
	if cp.DuplicateReasons == nil {
		cp.DuplicateReasons = []DuplicateReasonRecord{}
	}
	if cp.Revocations == nil {
		cp.Revocations = []RevocationRecord{}
	}
	return cp
}

func (s *AuditStore) persistLocked() error {
	s.doc.UpdatedAt = time.Now()
	raw, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal audit: %w", err)
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".audit-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp audit file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp audit: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp audit: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp audit: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("rename audit file: %w", err)
	}
	return nil
}
