package revoke

import (
	"path/filepath"
	"sync"
	"time"
)

// Service 是附件引用撤销的领域服务，组合 JSON 审计存储、哈希证据链、
// mock 附件块存储与本地 mock 授权理由中心；所有方法并发安全。
type Service struct {
	mu       sync.Mutex
	clock    Clock
	dataDir  string
	audit    *AuditStore
	evidence *EvidenceStore
	blobs    *BlobStore
	mockAuth *MockReasonAuthority

	attachments map[string]*Attachment
	sessions    map[string]*Session
	answers     map[string]*Answer
	tasks       map[string]*Task
	refs        map[string]*Reference
	edgeIndex   map[string]string

	attachmentOrder []string
	refOrder        []string

	// demoWorld 记录是否已播种演示世界及其固定 ID。
	demoSeeded bool
}

// NewService 在 dataDir 下初始化全部存储并加载已有 JSON 记录。
func NewService(dataDir string, clock Clock) (*Service, error) {
	if clock == nil {
		clock = SystemClock{}
	}
	if dataDir == "" {
		dataDir = "data"
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	auditStore, err := NewAuditStore(abs)
	if err != nil {
		return nil, err
	}
	evidenceStore, err := NewEvidenceStore(abs, clock)
	if err != nil {
		return nil, err
	}
	blobStore, err := NewBlobStore(abs)
	if err != nil {
		return nil, err
	}
	return &Service{
		clock:       clock,
		dataDir:     abs,
		audit:       auditStore,
		evidence:    evidenceStore,
		blobs:       blobStore,
		mockAuth:    NewMockReasonAuthority(clock),
		attachments: map[string]*Attachment{},
		sessions:    map[string]*Session{},
		answers:     map[string]*Answer{},
		tasks:       map[string]*Task{},
		refs:        map[string]*Reference{},
		edgeIndex:   map[string]string{},
	}, nil
}

// DataDir 返回数据目录绝对路径。
func (s *Service) DataDir() string { return s.dataDir }

// AuditPath 返回 audit.json 路径。
func (s *Service) AuditPath() string { return s.audit.Path() }

// EvidencePath 返回 evidence-chain.json 路径。
func (s *Service) EvidencePath() string { return s.evidence.Path() }

// AuditSnapshot 返回审计文档深拷贝。
func (s *Service) AuditSnapshot() AuditDocument { return s.audit.Snapshot() }

// EvidenceEvents 返回证据链事件拷贝。
func (s *Service) EvidenceEvents() []Event { return s.evidence.Events() }

// VerifyEvidence 校验哈希证据链完整性。
func (s *Service) VerifyEvidence() error { return s.evidence.Verify() }

// MockAuthority 暴露本地 mock 理由中心（场景/测试使用）。
func (s *Service) MockAuthority() *MockReasonAuthority { return s.mockAuth }

// ListAttachments 返回全部附件（按播种顺序的拷贝）。
func (s *Service) ListAttachments() []*Attachment {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Attachment, 0, len(s.attachmentOrder))
	for _, id := range s.attachmentOrder {
		if a, ok := s.attachments[id]; ok {
			cp := *a
			out = append(out, &cp)
		}
	}
	return out
}

// GetAttachment 返回附件拷贝；不存在返回 ErrNotFound。
func (s *Service) GetAttachment(id string) (*Attachment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.attachments[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *a
	return &cp, nil
}

// ListReferences 返回全部引用（按创建顺序的拷贝）。
func (s *Service) ListReferences() []*Reference {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Reference, 0, len(s.refOrder))
	for _, id := range s.refOrder {
		if r, ok := s.refs[id]; ok {
			cp := *r
			out = append(out, &cp)
		}
	}
	return out
}

// GetReference 返回单条引用拷贝。
func (s *Service) GetReference(id string) (*Reference, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.refs[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *r
	return &cp, nil
}

// now 返回服务时钟当前时间。
func (s *Service) now() time.Time { return s.clock.Now() }

// appendChainEvent 追加证据链事件，并把最新链头锚点同步到 audit.json，
// 保证两个 JSON 文件中的证据锚点始终与链尾一致。调用方通常持有 s.mu。
func (s *Service) appendChainEvent(typ, actor string, details map[string]any) (Event, error) {
	evt, err := s.evidence.Append(typ, actor, details)
	if err != nil {
		return Event{}, err
	}
	count, head := s.evidence.Head()
	if err := s.audit.Update(func(doc *AuditDocument) {
		doc.Evidence = EvidenceRef{File: "evidence-chain.json", Count: count, HeadHash: head}
	}); err != nil {
		return Event{}, err
	}
	return evt, nil
}
