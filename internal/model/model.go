package model

// Verdict 是一条事实主张的支持等级。
type Verdict string

const (
	VerdictSupported Verdict = "supported" // 支持
	VerdictPartial   Verdict = "partial"   // 部分支持
	VerdictRefuted   Verdict = "refuted"   // 反驳
	VerdictUncovered Verdict = "uncovered" // 未覆盖
	VerdictPending   Verdict = "pending"   // 尚未判定
)

// VerdictLabel 返回中文展示标签。
func VerdictLabel(v Verdict) string {
	switch v {
	case VerdictSupported:
		return "支持"
	case VerdictPartial:
		return "部分支持"
	case VerdictRefuted:
		return "反驳"
	case VerdictUncovered:
		return "未覆盖"
	case VerdictPending:
		return "待判定"
	default:
		return string(v)
	}
}

// Snippet 是一条引用片段。
type Snippet struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Text    string `json:"text"`
	Version int    `json:"version"`
}

// Claim 是一条带核查状态的事实主张。
type Claim struct {
	ID             string   `json:"id"`
	Text           string   `json:"text"`
	AlignmentIDs   []string `json:"alignmentIds"`
	Verdict        Verdict  `json:"verdict"`
	Reason         string   `json:"reason"`
	Source         string   `json:"source"` // model / mock / human
	Fingerprint    string   `json:"fingerprint"`
	Stale          bool     `json:"stale"`
	HumanConfirmed bool     `json:"humanConfirmed"`
	ConfirmedAt    string   `json:"confirmedAt,omitempty"` // 人工确认时间（RFC3339）
	UpdatedAt      string   `json:"updatedAt"`
}

// State 是核查工作区的完整状态，持久化到 JSON 文件。
// 支持等级（Verdict）与人工确认时间（ConfirmedAt）统一由该 JSON 维护。
type State struct {
	AnswerPath string   `json:"answerPath"`
	Seq        int      `json:"seq"`
	Claims     []*Claim `json:"claims"`
}

// Event 是一次不可变操作记录，用于回放核查页。
type Event struct {
	Seq       int    `json:"seq"`
	Type      string `json:"type"` // ingest / judge / update / confirm
	At        string `json:"at"`
	ClaimID   string `json:"claimId"`
	Detail    string `json:"detail,omitempty"`
	ClaimSnap *Claim `json:"claimSnapshot,omitempty"`
}
