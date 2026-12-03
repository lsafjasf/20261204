package judge

import (
	"encoding/json"
	"os"
	"strings"

	"factcheck/internal/model"
)

// Decision 是一次判定结果。Source 区分模型与本地 mock。
type Decision struct {
	Verdict model.Verdict
	Reason  string
	Source  string
}

// Judge 抽象判定后端。生产环境可替换为真实模型实现，
// 本系统默认使用完全确定性的本地 mock。
type Judge interface {
	Judge(claimText string, aligned []model.Snippet) Decision
}

// Rule 是一条本地 mock 判定规则。
// ClaimKeywords 必须全部出现在主张文本中，Keywords 必须全部出现在对齐片段中，
// 两组条件同时满足才给出对应等级，避免片段里的否定词作用到无关主张。
type Rule struct {
	Keywords      []string      `json:"keywords"`
	ClaimKeywords []string      `json:"claimKeywords"`
	Verdict       model.Verdict `json:"verdict"`
	Reason        string        `json:"reason"`
}

// MockJudge 是确定性的本地判定器：
// 未对齐片段 -> 未覆盖；否则按规则表给出部分支持/反驳/支持。
type MockJudge struct {
	Rules []Rule
}

// NewMock 从规则 JSON 文件加载规则；文件不存在时使用内置默认规则。
func NewMock(rulesPath string) (*MockJudge, error) {
	if rulesPath == "" {
		return &MockJudge{Rules: DefaultRules()}, nil
	}
	data, err := os.ReadFile(rulesPath)
	if err != nil {
		return nil, err
	}
	rules := []Rule{}
	if err := json.Unmarshal(data, &rules); err != nil {
		return nil, err
	}
	return &MockJudge{Rules: rules}, nil
}

// Judge 执行确定性判定。
func (m *MockJudge) Judge(claimText string, aligned []model.Snippet) Decision {
	if len(aligned) == 0 {
		return Decision{
			Verdict: model.VerdictUncovered,
			Reason:  "没有任何引用片段与该主张对齐，引用集合未覆盖该主张",
			Source:  "mock",
		}
	}
	corpus := strings.Builder{}
	for _, sn := range aligned {
		corpus.WriteString(sn.Text)
		corpus.WriteString("\n")
	}
	text := corpus.String()
	for _, rule := range m.Rules {
		if !allContains(claimText, rule.ClaimKeywords) {
			continue
		}
		allHit := len(rule.Keywords) > 0
		if !allContains(text, rule.Keywords) {
			allHit = false
		}
		if allHit {
			return Decision{Verdict: rule.Verdict, Reason: rule.Reason, Source: "mock"}
		}
	}
	return Decision{
		Verdict: model.VerdictSupported,
		Reason:  "对齐片段包含主张的关键信息，且未触发部分支持/反驳规则",
		Source:  "mock",
	}
}

func allContains(text string, keywords []string) bool {
	if len(keywords) == 0 {
		return true
	}
	for _, kw := range keywords {
		if !strings.Contains(text, kw) {
			return false
		}
	}
	return true
}

// DefaultRules 覆盖部分支持与反驳两类需要本地 mock 给出的判断。
func DefaultRules() []Rule {
	return []Rule{
		{
			Keywords:      []string{"分代", "实验"},
			ClaimKeywords: []string{"分代"},
			Verdict:       model.VerdictPartial,
			Reason:        "片段显示 GC 仅为分代做了实验性支持（基于弱指针的代际实验），并非默认开启的完整分代 GC",
		},
		{
			Keywords:      []string{"没有移除"},
			ClaimKeywords: []string{"移除"},
			Verdict:       model.VerdictRefuted,
			Reason:        "片段明确说明 os 包没有移除，只是新增了 os.Root；与“被移除”的主张相矛盾",
		},
		{
			Keywords:      []string{"默认关闭"},
			ClaimKeywords: []string{"默认启用"},
			Verdict:       model.VerdictPartial,
			Reason:        "片段显示该能力默认关闭、需要显式开启，主张声称默认启用，只覆盖了部分事实",
		},
	}
}
