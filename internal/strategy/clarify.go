package strategy

import (
	"fmt"
	"strings"

	"escsearch/internal/retrieval"
)

// Clarifier 是纯本地的 mock 澄清问题生成器：
// 只使用规则与内置模板，不调用任何真实大模型或外部服务。
type Clarifier struct{}

// NewClarifier 创建本地澄清器。
func NewClarifier() *Clarifier { return &Clarifier{} }

// Ask 根据当前查询和已收集证据生成一个澄清问题。
func (c *Clarifier) Ask(query string, evidence []Evidence) Clarification {
	tokens := retrieval.Tokenize(query)
	categories := map[string]int{}
	for _, ev := range evidence {
		categories[ev.Category]++
	}
	topCategory := ""
	topCount := 0
	for category, count := range categories {
		if count > topCount {
			topCategory, topCount = category, count
		}
	}

	question := fmt.Sprintf("关于「%s」，您更想了解哪个方向？", strings.TrimSpace(query))
	options := []string{"补充具体的错误现象或报错信息", "限定时间范围或资源实例", "只看操作步骤与解决方案"}
	reason := "预算已耗尽且置信度仍不足，需要用户补充信息以缩小检索范围"

	if topCategory != "" {
		question = fmt.Sprintf("现有证据主要集中在「%s」方向，这与您的预期一致吗？", topCategory)
		options = []string{
			fmt.Sprintf("是，继续围绕%s深入", topCategory),
			"不是，我想换一个方向",
			"我来补充更具体的关键词",
		}
	}
	if len(tokens) <= 2 {
		question = fmt.Sprintf("查询「%s」关键词较少，能否补充更多细节？", strings.TrimSpace(query))
		options = []string{"补充业务场景", "补充涉及的产品或组件名称", "补充期望的结果类型"}
	}
	return Clarification{
		Question: question,
		Options:  options,
		Reason:   reason,
		Mock:     true,
	}
}
