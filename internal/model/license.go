// Package model defines the domain types for the knowledge citation
// license audit.
//
// The three audited license dimensions are carried entirely by the Go 1.24
// standard library:
//
//   - allowed uses are typed string sets checked with maps/slices helpers;
//   - regional restrictions are region codes (CN/EU/US/GLOBAL) interpreted
//     together with IANA time zones loaded through time.LoadLocation;
//   - validity is a calendar-date window evaluated as time.Time instants.
//
// There is no third-party dependency anywhere in the module.
package model

import "time"

// Use is one permitted or intended citation usage purpose.
type Use string

const (
	UseResearch       Use = "research"       // 研究
	UseEducation      Use = "education"      // 教学
	UseCitation       Use = "citation"       // 引用与署名
	UseInternal       Use = "internal"       // 组织内部使用
	UseCommercial     Use = "commercial"     // 商业用途
	UseRedistribution Use = "redistribution" // 再分发
	UseModification   Use = "modification"   // 修改与衍生作品
	UsePublicWeb      Use = "public_web"     // 公开发布到网站/产品
	UseAITraining     Use = "ai_training"    // 模型训练
)

// AllUses lists every supported usage in stable order.
var AllUses = []Use{
	UseResearch, UseEducation, UseCitation, UseInternal,
	UseCommercial, UseRedistribution, UseModification, UsePublicWeb, UseAITraining,
}

// ViolationKind identifies one license dimension that blocks a citation.
type ViolationKind string

const (
	ViolationUse          ViolationKind = "use_not_allowed"          // 用途超出允许范围
	ViolationRegion       ViolationKind = "region_restricted"        // 地区限制或禁运
	ViolationExpired      ViolationKind = "license_expired"          // 许可已过有效期
	ViolationNotEffective ViolationKind = "license_not_effective"    // 许可尚未到生效日
	ViolationWindowBad    ViolationKind = "license_window_invalid"   // 有效期数据无法解析
	ViolationPageMissing  ViolationKind = "license_page_unavailable" // 许可证页接口不可读
)

// RegionWildcards are region codes that match every jurisdiction.
var RegionWildcards = map[string]bool{"GLOBAL": true, "WORLD": true, "*": true}

// RegionBlocs groups equivalent jurisdiction codes for coarse matching.
var RegionBlocs = map[string]string{"EEA": "EU", "EU": "EU"}

// License carries the audited permission terms of one source.
type License struct {
	LicenseID           string   `json:"license_id"`
	Name                string   `json:"name"`
	Version             string   `json:"version,omitempty"`
	AllowedUses         []Use    `json:"allowed_uses"`
	RequiresAttribution bool     `json:"requires_attribution"`
	AllowedRegions      []string `json:"allowed_regions"` // 空或含 GLOBAL 表示全球允许
	DeniedRegions       []string `json:"denied_regions,omitempty"`
	ValidFrom           string   `json:"valid_from"`  // YYYY-MM-DD（按 ValidityTZ 日历日）
	ValidTo             string   `json:"valid_to"`    // YYYY-MM-DD（9999-12-31 视为长期）
	ValidityTZ          string   `json:"validity_tz"` // IANA 时区，例如 Asia/Shanghai
	PageURL             string   `json:"page_url,omitempty"`
	TermsSummary        string   `json:"terms_summary,omitempty"`
}

// Source is a citable knowledge source with its license terms.
type Source struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Publisher string   `json:"publisher"`
	SourceURL string   `json:"source_url"`
	Tags      []string `json:"tags,omitempty"`
	License   License  `json:"license"`
}

// CitationRequest is one planned knowledge citation whose license must be
// audited before publication.
type CitationRequest struct {
	ID           string `json:"id"`
	KnowledgeID  string `json:"knowledge_id"`
	Title        string `json:"title"`
	SourceID     string `json:"source_id"`
	IntendedUses []Use  `json:"intended_uses"`
	Region       string `json:"region"`
	Note         string `json:"note,omitempty"`

	// Resolution is filled after a conflict is handled.
	ReplacementSourceID string     `json:"replacement_source_id,omitempty"`
	ResolutionNote      string     `json:"resolution_note,omitempty"`
	ResolvedAt          *time.Time `json:"resolved_at,omitempty"`
}

// Registry is the seeded input workspace: sources plus citation requests.
type Registry struct {
	Version     int               `json:"version"`
	GeneratedAt time.Time         `json:"generated_at"`
	Sources     []Source          `json:"sources"`
	Citations   []CitationRequest `json:"citations"`
}

func (r Registry) Source(id string) (Source, bool) {
	for _, s := range r.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return Source{}, false
}

func (r Registry) Citation(id string) (CitationRequest, bool) {
	for _, c := range r.Citations {
		if c.ID == id {
			return c, true
		}
	}
	return CitationRequest{}, false
}

// LicensePage is the human-readable license page fetched through the HTTP
// interface of the local mock service.
type LicensePage struct {
	SourceID   string    `json:"source_id"`
	LicenseID  string    `json:"license_id"`
	Title      string    `json:"title"`
	PageURL    string    `json:"page_url"`
	Language   string    `json:"language"`
	Body       string    `json:"body"`
	Excerpt    string    `json:"excerpt"`
	SHA256     string    `json:"sha256"`
	Via        string    `json:"via"`
	StatusCode int       `json:"status_code"`
	FetchedAt  time.Time `json:"fetched_at"`
}

// Violation is one concrete license mismatch with expected/actual evidence.
type Violation struct {
	Kind      ViolationKind `json:"kind"`
	Dimension string        `json:"dimension"` // use | region | validity | page
	Message   string        `json:"message"`
	Expected  string        `json:"expected,omitempty"`
	Actual    string        `json:"actual,omitempty"`
}

// Replacement is one alternative source suggested by the local mock. The
// mock owns the suggestion; the audit engine re-checks its license terms.
type Replacement struct {
	SourceID  string  `json:"source_id"`
	Title     string  `json:"title"`
	Publisher string  `json:"publisher"`
	Reason    string  `json:"reason"`
	Score     float64 `json:"score"`
	License   License `json:"license"`
	PageURL   string  `json:"page_url,omitempty"`
}

// SuggestRequest is the POST payload to the mock replacement endpoint.
type SuggestRequest struct {
	CitationID string      `json:"citation_id"`
	SourceID   string      `json:"source_id"`
	Title      string      `json:"title"`
	Uses       []Use       `json:"uses"`
	Region     string      `json:"region"`
	AuditAt    time.Time   `json:"audit_at"`
	Violations []Violation `json:"violations"`
	Limit      int         `json:"limit,omitempty"`
}

// SuggestResponse is the mock replacement response.
type SuggestResponse struct {
	CitationID          string        `json:"citation_id"`
	SourceID            string        `json:"source_id"`
	MockVersion         string        `json:"mock_version"`
	Suggestions         []Replacement `json:"suggestions"`
	NoReplacementReason string        `json:"no_replacement_reason,omitempty"`
}
