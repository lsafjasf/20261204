package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Planner 把自然语言问题转换为结构化查询计划。
// 这是本地 mock 实现：不调用外部模型，仅用 Go 标准库做确定性解析，
// 便于离线演示与测试。生产环境可替换为真实模型调用，计划结构不变。
type Planner struct {
	now func() time.Time
}

func NewPlanner() *Planner {
	return &Planner{now: time.Now}
}

var riskWords = map[string][]string{
	"critical": {"严重", "致命", "critical"},
	"high":     {"高风险", "高危", "high"},
	"medium":   {"中风险", "中危", "medium"},
	"low":      {"低风险", "低危", "low"},
}

var callerPat = regexp.MustCompile(`(?i)(?:调用者|caller|用户|user)[:：\s]+([a-z0-9_.@-]+)`)
var toolPat = regexp.MustCompile(`(?i)(?:工具|tool)[:：\s]+([a-z0-9_.-]+)`)
var datePat = regexp.MustCompile(`(\d{4})[-/年](\d{1,2})[-/月](\d{1,2})`)
var lastNDaysPat = regexp.MustCompile(`(?:最近|过去|近)\s*(\d+)\s*天`)

// Plan 把问题解析为时间、调用者、工具、风险过滤条件，并记录每条依据。
func (p *Planner) Plan(question string) QueryPlan {
	plan := QueryPlan{Question: question}
	q := strings.TrimSpace(question)
	lower := strings.ToLower(q)
	now := p.now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	dayEnd := dayStart.AddDate(0, 0, 1)

	switch {
	case strings.Contains(q, "今天"):
		plan.From, plan.To = dayStart, dayEnd
		plan.Rationale = append(plan.Rationale, "时间: “今天” → 今日全天")
	case strings.Contains(q, "昨天"):
		plan.From = dayStart.AddDate(0, 0, -1)
		plan.To = dayStart
		plan.Rationale = append(plan.Rationale, "时间: “昨天” → 昨日全天")
	case strings.Contains(q, "本周"):
		plan.From, plan.To = dayStart.AddDate(0, 0, -int(now.Weekday())), dayEnd
		plan.Rationale = append(plan.Rationale, "时间: “本周” → 周日至今日结束")
	default:
		if m := lastNDaysPat.FindStringSubmatch(q); m != nil {
			var n int
			fmt.Sscanf(m[1], "%d", &n)
			plan.From, plan.To = dayStart.AddDate(0, 0, -n), dayEnd
			plan.Rationale = append(plan.Rationale, fmt.Sprintf("时间: “最近%d天” → %d 天前至今日结束", n, n))
		} else if m := datePat.FindStringSubmatch(q); m != nil {
			var y, mo, d int
			fmt.Sscanf(m[1], "%d", &y)
			fmt.Sscanf(m[2], "%d", &mo)
			fmt.Sscanf(m[3], "%d", &d)
			plan.From = time.Date(y, time.Month(mo), d, 0, 0, 0, 0, now.Location())
			plan.To = plan.From.AddDate(0, 0, 1)
			plan.Rationale = append(plan.Rationale, fmt.Sprintf("时间: 指定日期 %04d-%02d-%02d 全天", y, mo, d))
		}
	}

	for risk, words := range riskWords {
		for _, w := range words {
			if strings.Contains(lower, strings.ToLower(w)) {
				plan.Risks = append(plan.Risks, risk)
				plan.Rationale = append(plan.Rationale, fmt.Sprintf("风险: “%s” → %s", w, risk))
				break
			}
		}
	}

	if m := callerPat.FindStringSubmatch(q); m != nil {
		plan.Callers = append(plan.Callers, m[1])
		plan.Rationale = append(plan.Rationale, fmt.Sprintf("调用者: “%s”", m[1]))
	}
	if m := toolPat.FindStringSubmatch(q); m != nil {
		plan.Tools = append(plan.Tools, m[1])
		plan.Rationale = append(plan.Rationale, fmt.Sprintf("工具: “%s”", m[1]))
	}

	// 剩余文本作为关键词，在 summary 中匹配。
	kw := q
	for _, re := range []*regexp.Regexp{callerPat, toolPat, datePat, lastNDaysPat} {
		kw = re.ReplaceAllString(kw, " ")
	}
	for _, w := range []string{"今天", "昨天", "本周", "的", "查询", "审计", "日志", "事件", "记录", "所有", "一下"} {
		kw = strings.ReplaceAll(kw, w, " ")
	}
	for _, words := range riskWords {
		for _, w := range words {
			kw = strings.ReplaceAll(kw, w, " ")
		}
	}
	kw = strings.Join(strings.Fields(kw), " ")
	if kw != "" {
		plan.Keyword = kw
		plan.Rationale = append(plan.Rationale, fmt.Sprintf("关键词: “%s” 匹配摘要", kw))
	}
	if len(plan.Rationale) == 0 {
		plan.Rationale = append(plan.Rationale, "未识别出过滤条件，返回全部事件")
	}
	return plan
}

// Execute 在数据快照上应用查询计划，每次调用都基于最新数据重新计算。
func Execute(plan QueryPlan, events []Event, traces map[string]Trace) []Event {
	var out []Event
	for _, e := range events {
		if !plan.From.IsZero() && e.Timestamp.Before(plan.From) {
			continue
		}
		if !plan.To.IsZero() && !e.Timestamp.Before(plan.To) {
			continue
		}
		if len(plan.Callers) > 0 && !containsFold(plan.Callers, e.Caller) {
			continue
		}
		if len(plan.Tools) > 0 && !containsFold(plan.Tools, e.Tool) {
			continue
		}
		if len(plan.Risks) > 0 && !containsFold(plan.Risks, e.Risk) {
			continue
		}
		if plan.Keyword != "" && !strings.Contains(strings.ToLower(e.Summary), strings.ToLower(plan.Keyword)) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func containsFold(list []string, v string) bool {
	for _, item := range list {
		if strings.EqualFold(item, v) {
			return true
		}
	}
	return false
}
