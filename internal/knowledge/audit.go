package knowledge

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// AuditType 审计事件类型。
type AuditType string

const (
	AuditRetrieve AuditType = "retrieve" // 生成答案并固化证据
	AuditExpire   AuditType = "expire"   // 新版本到达导致答案过期
	AuditIngest   AuditType = "ingest"   // 新版本入库
)

// AuditRecord 是可核对的一条历史记录，对应历史页面上的一行。
type AuditRecord struct {
	ID           string    `json:"id"`
	Type         AuditType `json:"type"`
	At           time.Time `json:"at"`
	Query        string    `json:"query,omitempty"`
	QueryAt      time.Time `json:"queryAt,omitempty"`
	DocumentID   string    `json:"documentId,omitempty"`
	VersionID    string    `json:"versionId,omitempty"`
	AnswerID     string    `json:"answerId,omitempty"`
	EvidenceID   string    `json:"evidenceId,omitempty"`
	SnapshotPath string    `json:"snapshotPath,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	Detail       string    `json:"detail,omitempty"`
}

// AuditStore 以追加式 JSONL 持久化审计记录，同时保留内存索引便于分页回看。
type AuditStore struct {
	path    string
	records []*AuditRecord
}

func NewAuditStore(baseDir string) (*AuditStore, error) {
	path := filepath.Join(baseDir, "audit.log.jsonl")
	store := &AuditStore{path: path}
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return nil, err
	}
	if err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *AuditStore) load() error {
	f, err := os.Open(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec AuditRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return err
		}
		s.records = append(s.records, &rec)
	}
	return scanner.Err()
}

// Append 追加一条审计记录并落盘（O_APPEND，保证只写不替）。
func (s *AuditStore) Append(rec *AuditRecord) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	s.records = append(s.records, rec)
	return nil
}

// List 按时间倒序返回记录，offset/limit 实现历史页面分页。
func (s *AuditStore) List(offset, limit int) []*AuditRecord {
	ordered := make([]*AuditRecord, len(s.records))
	copy(ordered, s.records)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].At.After(ordered[j].At)
	})
	if offset > len(ordered) {
		offset = len(ordered)
	}
	end := offset + limit
	if limit <= 0 || end > len(ordered) {
		end = len(ordered)
	}
	return ordered[offset:end]
}

// Count 返回审计记录总数。
func (s *AuditStore) Count() int { return len(s.records) }

// Get 按记录 ID 查找。
func (s *AuditStore) Get(id string) *AuditRecord {
	for _, rec := range s.records {
		if rec.ID == id {
			return rec
		}
	}
	return nil
}
