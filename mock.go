package main

import (
	"fmt"
	"math"
	"time"
)

// mockTrafficHistory 在本地生成过去 4 周的每日峰值流量，
// 代替真实流量平台，供规划页与预测接口使用。
func mockTrafficHistory(model string) []TrafficPoint {
	seed := 0
	for _, r := range model {
		seed += int(r)
	}
	base := 180.0 + float64(seed%40)
	now := time.Now()
	points := make([]TrafficPoint, 0, 28)
	for i := 27; i >= 0; i-- {
		day := now.AddDate(0, 0, -i)
		weekday := float64(day.Weekday())
		// 工作日更高 + 逐周增长 + 确定性波动
		weeklyGrowth := 1.0 + float64(27-i)/7.0*0.06
		weekdayFactor := 1.0
		if weekday == 0 || weekday == 6 {
			weekdayFactor = 0.72
		}
		noise := 1.0 + 0.08*math.Sin(float64(i*7+seed))
		peak := int(math.Round(base * weeklyGrowth * weekdayFactor * noise))
		points = append(points, TrafficPoint{Date: day.Format("2006-01-02"), Peak: peak})
	}
	return points
}

// ModelSuggestion 是 mock 的模型建议项。
type ModelSuggestion struct {
	Model   string  `json:"model"`
	Reason  string  `json:"reason"`
	Score   float64 `json:"score"`
	Latency string  `json:"latency"`
}

// mockModelSuggestions 返回本地 mock 的模型建议。
func mockModelSuggestions() []ModelSuggestion {
	return []ModelSuggestion{
		{Model: "chat-lite", Reason: "峰值流量平稳，轻量模型即可覆盖", Score: 0.92, Latency: "120ms"},
		{Model: "chat-pro", Reason: "复杂对话占比上升，建议保留部分高阶容量", Score: 0.81, Latency: "380ms"},
		{Model: "embed-v3", Reason: "检索调用集中在工作日，适合分批执行", Score: 0.77, Latency: "45ms"},
	}
}

// mockModels 返回参与规划的模型清单。
func mockModels() []string {
	return []string{"chat-lite", "chat-pro", "embed-v3"}
}

func effectiveCapacity(st State, model string) int {
	total := st.Quota
	for _, e := range st.Unlocked {
		if e.Model == model {
			total += e.Capacity
		}
	}
	for _, e := range st.Commitments {
		if e.Model == model {
			total += e.Capacity
		}
	}
	return total
}

func forecastEntry(model string, f Forecast) CapacityEntry {
	return CapacityEntry{
		ID:        fmt.Sprintf("fc-%s", model),
		Model:     model,
		Capacity:  f.Required,
		Source:    "forecast",
		Locked:    false,
		Note:      fmt.Sprintf("下周预测需求（%s 等级）", f.ServiceLevel),
		UpdatedAt: f.GeneratedAt,
	}
}
