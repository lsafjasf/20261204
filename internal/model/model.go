// Package model 定义知识库测试集生成器的核心领域类型。
//
// 所有持久化（批次结果、回归集、隔离记录、历史事件）均以这些类型的
// JSON 序列化形式留存，期望证据与样本来源是样本记录的一等字段。
package model

// 样本类型：应能回答 / 应明确拒答。
const (
	KindAnswerable = "answerable"
	KindRefuse     = "refuse"
)

// 样本审核状态。
const (
	StatusPending     = "pending"
	StatusApproved    = "approved"
	StatusRejected    = "rejected"
	StatusQuarantined = "quarantined"
)

// 隔离原因。
const (
	ReasonDuplicate   = "duplicate"
	ReasonAnswerLeak  = "answer_leak"
	ReasonInvalidSeed = "invalid_seed"
)

// 拒答原因。
const (
	RefusePermission = "permission_denied"
	RefuseVersion    = "version_unavailable"
	RefuseTopic      = "topic_out_of_scope"
)

// 期望证据类型。
const (
	EvidenceDocument = "document_span"
	EvidenceACL      = "acl_policy"
	EvidenceVersions = "version_catalog"
	EvidenceTopics   = "topic_catalog"
)

// Permission 是文档的访问密级，数值越大限制越强。
type Permission string

const (
	PermPublic       Permission = "public"
	PermInternal     Permission = "internal"
	PermConfidential Permission = "confidential"
)

// Rank 返回密级排序权重，用于角色可访问性判断。
func (p Permission) Rank() int {
	switch p {
	case PermPublic:
		return 1
	case PermInternal:
		return 2
	case PermConfidential:
		return 3
	default:
		return 0
	}
}

// Role 是模拟提问者的身份，may_read 为其可访问的密级列表。
type Role struct {
	ID      string       `json:"id"`
	Label   string       `json:"label"`
	MayRead []Permission `json:"may_read"`
	Policy  string       `json:"policy,omitempty"`
}

// CanRead 判断角色是否可以访问指定密级的文档。
func (r Role) CanRead(p Permission) bool {
	for _, level := range r.MayRead {
		if level == p {
			return true
		}
	}
	return false
}

// RolesFile 对应 mock/roles.json。
type RolesFile struct {
	Levels      []Permission      `json:"levels"`
	LevelLabels map[string]string `json:"level_labels,omitempty"`
	Roles       []Role            `json:"roles"`
}

// TopicInfo 描述一个知识库主题。
type TopicInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// VersionRef 标记一个已撤回（不可用）的版本。
type VersionRef struct {
	Topic   string `json:"topic"`
	Version string `json:"version"`
	Note    string `json:"note,omitempty"`
}

// CatalogFile 对应 mock/catalog.json。
type CatalogFile struct {
	Topics            []TopicInfo  `json:"topics"`
	WithdrawnVersions []VersionRef `json:"withdrawn_versions"`
}

// SourceRef 保留资料本身的来源指针。
type SourceRef struct {
	Type    string `json:"type"`
	File    string `json:"file"`
	Title   string `json:"title,omitempty"`
	AddedAt string `json:"added_at,omitempty"`
	Note    string `json:"note,omitempty"`
}

// Section 是文档中可作为期望证据的段落。
type Section struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// Document 是一篇带主题、版本、权限的本地 mock 资料。
type Document struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Topic    string     `json:"topic"`
	Version  string     `json:"version"`
	Perm     Permission `json:"permission"`
	Summary  string     `json:"summary,omitempty"`
	Source   SourceRef  `json:"source"`
	Sections []Section  `json:"sections"`
}

// SectionByID 返回指定段落，不存在返回 nil。
func (d *Document) SectionByID(id string) *Section {
	if d == nil {
		return nil
	}
	for i := range d.Sections {
		if d.Sections[i].ID == id {
			return &d.Sections[i]
		}
	}
	return nil
}

// DocumentsFile 对应 mock/documents.json。
type DocumentsFile struct {
	Documents []*Document `json:"documents"`
}

// Seed 是一条取自本地 mock 的问题种子，应答题与拒答题共用结构。
type Seed struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`
	Topic          string   `json:"topic"`
	Role           string   `json:"role"`
	Question       string   `json:"question"`
	MaterialID     string   `json:"material_id,omitempty"`
	SectionID      string   `json:"section_id,omitempty"`
	Version        string   `json:"version,omitempty"`
	RefuseReason   string   `json:"refuse_reason,omitempty"`
	ExpectedAnswer string   `json:"expected_answer,omitempty"`
	AnswerSpans    []string `json:"answer_spans,omitempty"`
	Note           string   `json:"note,omitempty"`
}

// SeedsFile 对应 mock/seeds*.json 与导入的种子覆盖文件。
type SeedsFile struct {
	Seeds []*Seed `json:"seeds"`
}

// MaterialPackage 是“新增资料”的本地 mock 包：可只含文档，
// 也可附带仅与该资料相关的问题种子。
type MaterialPackage struct {
	PackageID  string      `json:"package_id,omitempty"`
	ImportNote string      `json:"import_note,omitempty"`
	Material   *Document   `json:"material,omitempty"`
	Documents  []*Document `json:"documents,omitempty"`
	Seeds      []*Seed     `json:"seeds,omitempty"`
}

// Evidence 是样本的期望证据，随样本 JSON 持久化。
type Evidence struct {
	Type              string   `json:"type"`
	DocID             string   `json:"doc_id,omitempty"`
	Version           string   `json:"version,omitempty"`
	SectionID         string   `json:"section_id,omitempty"`
	Quote             string   `json:"quote,omitempty"`
	AnswerSpans       []string `json:"answer_spans,omitempty"`
	ExpectedAnswer    string   `json:"expected_answer,omitempty"`
	PolicyRef         string   `json:"policy_ref,omitempty"`
	Role              string   `json:"role,omitempty"`
	RoleLabel         string   `json:"role_label,omitempty"`
	Permission        string   `json:"permission,omitempty"`
	RoleMayRead       []string `json:"role_may_read,omitempty"`
	AvailableVersions []string `json:"available_versions,omitempty"`
	Topics            []string `json:"topics,omitempty"`
	Withdrawn         bool     `json:"withdrawn,omitempty"`
	Reason            string   `json:"reason,omitempty"`
}

// SampleSource 保留样本来源：哪条 mock 种子、哪个资料文件、哪个批次。
type SampleSource struct {
	Origin        string `json:"origin"`
	SeedID        string `json:"seed_id"`
	SeedFile      string `json:"seed_file"`
	MaterialID    string `json:"material_id,omitempty"`
	MaterialFile  string `json:"material_file,omitempty"`
	MaterialTitle string `json:"material_title,omitempty"`
	GeneratedBy   string `json:"generated_by"`
	BatchID       string `json:"batch_id"`
}

// QuarantineInfo 记录隔离原因与判定细节。
type QuarantineInfo struct {
	Reasons     []string `json:"reasons"`
	Details     []string `json:"details,omitempty"`
	DuplicateOf string   `json:"duplicate_of,omitempty"`
	DetectedAt  string   `json:"detected_at"`
}

// ReviewInfo 记录人工审核决策。
type ReviewInfo struct {
	Decision   string `json:"decision"`
	Reviewer   string `json:"reviewer"`
	Note       string `json:"note,omitempty"`
	ReviewedAt string `json:"reviewed_at"`
}

// Sample 是测试集中的一条样本（应答题或拒答题）。
type Sample struct {
	ID            string          `json:"id"`
	BatchID       string          `json:"batch_id"`
	Kind          string          `json:"kind"`
	Status        string          `json:"status"`
	Question      string          `json:"question"`
	Topic         string          `json:"topic"`
	PrincipalRole string          `json:"principal_role"`
	Permission    Permission      `json:"permission,omitempty"`
	DocID         string          `json:"doc_id,omitempty"`
	DocVersion    string          `json:"doc_version,omitempty"`
	RefuseReason  string          `json:"refuse_reason,omitempty"`
	Evidence      *Evidence       `json:"evidence,omitempty"`
	Source        SampleSource    `json:"source"`
	Fingerprint   string          `json:"fingerprint"`
	Quarantine    *QuarantineInfo `json:"quarantine,omitempty"`
	Review        *ReviewInfo     `json:"review,omitempty"`
	CreatedAt     string          `json:"created_at"`
}

// Scope 是按主题/版本/权限/资料进行增量生成的过滤条件。
type Scope struct {
	Name        string   `json:"name,omitempty"`
	Topics      []string `json:"topics,omitempty"`
	Versions    []string `json:"versions,omitempty"`
	Roles       []string `json:"roles,omitempty"`
	Kinds       []string `json:"kinds,omitempty"`
	MaterialIDs []string `json:"material_ids,omitempty"`
}

// BatchCounts 是批次结果的计数。
type BatchCounts struct {
	Total                int `json:"total"`
	Answerable           int `json:"answerable"`
	Refuse               int `json:"refuse"`
	Pending              int `json:"pending"`
	Approved             int `json:"approved"`
	Rejected             int `json:"rejected"`
	Quarantined          int `json:"quarantined"`
	SeedsSkippedMaterial int `json:"seeds_skipped_missing_material"`
}

// Batch 是“按批次的结果”，审核页 /batches/{id} 与 JSON 文件同源。
type Batch struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	CreatedAt string      `json:"created_at"`
	Scope     Scope       `json:"scope"`
	Counts    BatchCounts `json:"counts"`
	Samples   []*Sample   `json:"samples"`
}

// BatchSummary 是批次列表项。
type BatchSummary struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	CreatedAt string      `json:"created_at"`
	Scope     Scope       `json:"scope"`
	Counts    BatchCounts `json:"counts"`
}

// RegressionSet 是人工批准后进入的回归集（按题干指纹 upsert）。
type RegressionSet struct {
	UpdatedAt string    `json:"updated_at"`
	Samples   []*Sample `json:"samples"`
}

// QuarantineRecord 是隔离样本的只追加记录（JSONL）。
type QuarantineRecord struct {
	At          string       `json:"at"`
	BatchID     string       `json:"batch_id"`
	SampleID    string       `json:"sample_id"`
	Fingerprint string       `json:"fingerprint"`
	Kind        string       `json:"kind"`
	Topic       string       `json:"topic"`
	Question    string       `json:"question"`
	Reasons     []string     `json:"reasons"`
	Details     []string     `json:"details,omitempty"`
	DuplicateOf string       `json:"duplicate_of,omitempty"`
	Source      SampleSource `json:"source"`
	Evidence    *Evidence    `json:"evidence,omitempty"`
}

// Event 是控制面的只追加审计事件（JSONL）。
type Event struct {
	Seq         int64  `json:"seq"`
	At          string `json:"at"`
	Type        string `json:"type"`
	BatchID     string `json:"batch_id,omitempty"`
	SampleID    string `json:"sample_id,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Decision    string `json:"decision,omitempty"`
	Reviewer    string `json:"reviewer,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

// ImportResult 描述一次新增资料导入的结果。
type ImportResult struct {
	Path      string      `json:"path"`
	SavedPath string      `json:"saved_path"`
	DocIDs    []string    `json:"doc_ids"`
	SeedIDs   []string    `json:"seed_ids"`
	Documents []*Document `json:"documents"`
	Seeds     []*Seed     `json:"seeds"`
}
