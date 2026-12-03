package revoke

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// AuditMarker 是撤销后保留的“最小审计标识”：只有可追溯 ID 与时间，
// 不含附件正文等任何业务内容，满足撤权后最小留痕要求。
type AuditMarker struct {
	AuditID      string    `json:"audit_id"`
	AttachmentID string    `json:"attachment_id"`
	RevocationID string    `json:"revocation_id"`
	At           time.Time `json:"at"`
}

// RefSummary 是撤权记录中对单条引用的最小描述。
type RefSummary struct {
	ReferenceID string   `json:"reference_id"`
	Layer       Layer    `json:"layer"`
	SourceID    string   `json:"source_id"`
	State       RefState `json:"state"`
}

// RevocationRecord 记录一次附件引用撤销及其沿三层查找到的全部引用。
type RevocationRecord struct {
	ID           string       `json:"id"`
	AuditID      string       `json:"audit_id"`
	AttachmentID string       `json:"attachment_id"`
	Operator     string       `json:"operator"`
	Reason       string       `json:"reason"`
	Trigger      string       `json:"trigger"`
	At           time.Time    `json:"at"`
	ReferenceIDs []string     `json:"reference_ids"`
	References   []RefSummary `json:"references"`
}

// ReauthorizationRecord 记录一次引用恢复：理由由本地 mock 授权中心生成。
type ReauthorizationRecord struct {
	ID             string    `json:"id"`
	ReferenceID    string    `json:"reference_id"`
	AttachmentID   string    `json:"attachment_id"`
	Layer          Layer     `json:"layer"`
	SourceID       string    `json:"source_id"`
	RequestedBy    string    `json:"requested_by"`
	Hint           string    `json:"hint,omitempty"`
	Reason         string    `json:"reason"`
	MockAuthzID    string    `json:"mock_authz_id"`
	MockIssuer     string    `json:"mock_issuer"`
	ReasonTemplate string    `json:"reason_template"`
	ValidFor       string    `json:"valid_for"`
	At             time.Time `json:"at"`
}

// PendingCleanup 是“仍参与运行任务的附件”的延迟清理条目。
type PendingCleanup struct {
	ID           string     `json:"id"`
	AttachmentID string     `json:"attachment_id"`
	RevocationID string     `json:"revocation_id"`
	AuditID      string     `json:"audit_id"`
	TriggerRefID string     `json:"trigger_ref_id"`
	WaitingTasks []string   `json:"waiting_tasks"`
	Status       string     `json:"status"` // pending / cleaned
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	CleanedAt    *time.Time `json:"cleaned_at,omitempty"`
	BlobDeleted  bool       `json:"blob_deleted"`
}

// EvidenceRef 是审计文档与哈希证据链文件之间的锚点。
type EvidenceRef struct {
	File     string `json:"file"`
	Count    int    `json:"count"`
	HeadHash string `json:"head_hash"`
}

// AuditDocument 是同步到 audit.json 的完整状态：最小审计标识、
// 撤权记录、恢复授权记录与延迟清理队列。
type AuditDocument struct {
	Version          int                     `json:"version"`
	UpdatedAt        time.Time               `json:"updated_at"`
	AuditMarkers     []AuditMarker           `json:"audit_markers"`
	Revocations      []RevocationRecord      `json:"revocations"`
	Reauthorizations []ReauthorizationRecord `json:"reauthorizations"`
	PendingCleanups  []PendingCleanup        `json:"pending_cleanups"`
	Evidence         EvidenceRef             `json:"evidence"`
}

// AuditStore 把最小审计标识与延迟清理队列等状态持久化到 audit.json。
// 写入采用临时文件 + fsync + 原子 rename，进程重启自动加载。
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
	store := &AuditStore{path: path, doc: emptyAuditDocument()}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &store.doc); err != nil {
			return nil, fmt.Errorf("parse audit file %s: %w", path, err)
		}
		normalizeAudit(&store.doc)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read audit file %s: %w", path, err)
	}
	return store, nil
}

func emptyAuditDocument() AuditDocument {
	return AuditDocument{
		Version:          1,
		AuditMarkers:     []AuditMarker{},
		Revocations:      []RevocationRecord{},
		Reauthorizations: []ReauthorizationRecord{},
		PendingCleanups:  []PendingCleanup{},
		Evidence:         EvidenceRef{File: "evidence-chain.json"},
	}
}

func normalizeAudit(doc *AuditDocument) {
	if doc.Version == 0 {
		doc.Version = 1
	}
	if doc.AuditMarkers == nil {
		doc.AuditMarkers = []AuditMarker{}
	}
	if doc.Revocations == nil {
		doc.Revocations = []RevocationRecord{}
	}
	if doc.Reauthorizations == nil {
		doc.Reauthorizations = []ReauthorizationRecord{}
	}
	if doc.PendingCleanups == nil {
		doc.PendingCleanups = []PendingCleanup{}
	}
	if doc.Evidence.File == "" {
		doc.Evidence.File = "evidence-chain.json"
	}
}

// Path 返回 audit.json 路径。
func (s *AuditStore) Path() string { return s.path }

// Update 在锁内修改文档并原子落盘；fn 返回错误时不写入。
func (s *AuditStore) Update(fn func(doc *AuditDocument)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.doc)
	return s.persistLocked()
}

// Snapshot 返回审计文档的深拷贝，供 HTTP 与场景读取。
func (s *AuditStore) Snapshot() AuditDocument {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cp AuditDocument
	raw, _ := json.Marshal(s.doc)
	_ = json.Unmarshal(raw, &cp)
	normalizeAudit(&cp)
	return cp
}

func (s *AuditStore) persistLocked() error {
	s.doc.UpdatedAt = time.Now()
	raw, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal audit: %w", err)
	}
	return atomicWriteJSON(s.path, raw)
}

// atomicWriteJSON 以临时文件 + fsync + rename 原子写入 JSON。
func atomicWriteJSON(path string, raw []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".json-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename %s: %w", path, err)
	}
	return nil
}
