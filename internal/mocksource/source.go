// Package mocksource provides a fully local stand-in for external evidence
// sources. No network calls are made: new supporting or opposing evidence is
// generated from an in-memory fixture set.
package mocksource

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"evmat/internal/evidence"
)

// Record is a raw item returned by a mock source.
type Record struct {
	Source     string
	Title      string
	Content    string
	Stance     evidence.Stance
	TTL        time.Duration
	Confidence evidence.Confidence
	Scope      string
}

var fixtures = map[string][]Record{
	"default": {
		{
			Source:     "mock://lab-notes",
			Title:      "本地实验复现记录",
			Content:    "mock 数据：在对照实验中观察到与结论一致的指标变化。",
			Stance:     evidence.StanceSupport,
			TTL:        72 * time.Hour,
			Confidence: evidence.ConfidenceMedium,
			Scope:      "内部测试环境",
		},
		{
			Source:     "mock://field-report",
			Title:      "现场反馈摘要",
			Content:    "mock 数据：现场样本中存在与结论相矛盾的反例。",
			Stance:     evidence.StanceAgainst,
			TTL:        48 * time.Hour,
			Confidence: evidence.ConfidenceLow,
			Scope:      "试点区域",
		},
		{
			Source:     "mock://open-question",
			Title:      "待核实线索",
			Content:    "mock 数据：来源材料不完整，暂无法判断支持或反对。",
			Stance:     evidence.StanceUnknown,
			TTL:        24 * time.Hour,
			Confidence: evidence.ConfidenceLow,
			Scope:      "待核实",
		},
	},
}

// Source is the local mock evidence source.
type Source struct {
	now func() time.Time
}

// New builds a mock source.
func New() *Source { return &Source{now: time.Now} }

// SetNow overrides the clock; intended for tests.
func (s *Source) SetNow(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

// Fetch returns one deterministic mock record for the requested stance. The
// record varies per conclusion so repeated fetches stay distinguishable.
func (s *Source) Fetch(conclusion string, stance evidence.Stance) (Record, error) {
	base := fixtures["default"][0]
	for _, r := range fixtures["default"] {
		if r.Stance == stance {
			base = r
			break
		}
	}
	sum := sha256.Sum256([]byte(conclusion + "|" + string(stance) + "|" + s.now().Format(time.RFC3339)))
	base.Title = base.Title + " #" + hex.EncodeToString(sum[:])[:6]
	return base, nil
}

// ToAddInput adapts a mock record for Store.Add.
func (s *Source) ToAddInput(conclusion string, r Record) evidence.AddInput {
	expires := s.now().Add(r.TTL)
	return evidence.AddInput{
		Conclusion: conclusion,
		Stance:     r.Stance,
		Source:     r.Source,
		Title:      r.Title,
		Content:    r.Content,
		Confidence: r.Confidence,
		Scope:      r.Scope,
		ExpiresAt:  &expires,
	}
}
