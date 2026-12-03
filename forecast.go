package main

import (
	"math"
	"sort"
	"time"
)

// ServiceLevel 描述服务等级目标，决定冗余系数与排队容忍度。
type ServiceLevel struct {
	Name           string  `json:"name"`           // e.g. "gold"
	Availability   float64 `json:"availability"`   // e.g. 0.999
	HeadroomFactor float64 `json:"headroomFactor"` // 峰值冗余系数
	QueueBudgetSec float64 `json:"queueBudgetSec"` // 可容忍排队时长
}

var serviceLevels = map[string]ServiceLevel{
	"gold":   {Name: "gold", Availability: 0.999, HeadroomFactor: 1.30, QueueBudgetSec: 2},
	"silver": {Name: "silver", Availability: 0.995, HeadroomFactor: 1.15, QueueBudgetSec: 10},
	"bronze": {Name: "bronze", Availability: 0.99, HeadroomFactor: 1.05, QueueBudgetSec: 30},
}

// TrafficPoint 是 mock 流量历史中的一个采样点（每日峰值）。
type TrafficPoint struct {
	Date string `json:"date"`
	Peak int    `json:"peak"`
}

// Forecast 是对下周并发需求的预测结果。
type Forecast struct {
	Model          string    `json:"model"`
	ServiceLevel   string    `json:"serviceLevel"`
	PredictedPeak  int       `json:"predictedPeak"`
	Required       int       `json:"required"` // 含服务等级冗余后的需求
	Effective      int       `json:"effective"`
	Gap            int       `json:"gap"` // 缺口，<=0 表示无缺口
	GeneratedAt    time.Time `json:"generatedAt"`
	HistorySamples int       `json:"historySamples"`
}

// percentile 使用线性插值计算样本分位数（纯标准库实现）。
func percentile(samples []float64, p float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sorted := make([]float64, len(samples))
	copy(sorted, samples)
	sort.Float64s(sorted)
	if len(sorted) == 1 {
		return sorted[0]
	}
	rank := p / 100 * float64(len(sorted)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return sorted[lo]
	}
	frac := rank - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// weeklyTrend 用首末周均值估计周增长率，限制在 [0, 0.5]。
func weeklyTrend(samples []float64) float64 {
	if len(samples) < 14 {
		return 0
	}
	avg := func(xs []float64) float64 {
		sum := 0.0
		for _, x := range xs {
			sum += x
		}
		return sum / float64(len(xs))
	}
	first, last := avg(samples[:7]), avg(samples[len(samples)-7:])
	if first <= 0 {
		return 0
	}
	weeks := float64(len(samples)/7 - 1)
	if weeks < 1 {
		weeks = 1
	}
	growth := math.Pow(last/first, 1/weeks) - 1
	return math.Max(0, math.Min(0.5, growth))
}

// ForecastNextWeek 基于历史峰值与服务等级预测下周并发缺口。
func ForecastNextWeek(model string, history []TrafficPoint, level ServiceLevel, effective int) Forecast {
	samples := make([]float64, 0, len(history))
	for _, tp := range history {
		samples = append(samples, float64(tp.Peak))
	}
	base := percentile(samples, 95)
	trend := weeklyTrend(samples)
	predicted := int(math.Ceil(base * (1 + trend)))
	required := int(math.Ceil(float64(predicted) * level.HeadroomFactor))
	gap := required - effective
	if gap < 0 {
		gap = 0
	}
	return Forecast{
		Model:          model,
		ServiceLevel:   level.Name,
		PredictedPeak:  predicted,
		Required:       required,
		Effective:      effective,
		Gap:            gap,
		GeneratedAt:    time.Now(),
		HistorySamples: len(samples),
	}
}

// Plan 是补缺口的一种方案，含成本估算；获批前不改变配额。
type Plan struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"` // reserve | queue | batch
	Title        string  `json:"title"`
	Model        string  `json:"model"`
	CapacityGain int     `json:"capacityGain"` // 获批后增加的并发
	QuotaAfter   int     `json:"quotaAfter"`
	Cost         float64 `json:"cost"` // 下周预估成本（元）
	Currency     string  `json:"currency"`
	Tradeoff     string  `json:"tradeoff"`
}

const (
	reserveCostPerConcDay = 38.0 // 预留实例单价：元/并发/天
	queueCostPerConcDay   = 12.0 // 排队缓冲单价
	batchCostPerConcDay   = 18.0 // 分批调度单价
)

// BuildPlans 针对缺口生成预留、排队、分批执行三种方案及成本。
func BuildPlans(model string, gap, quota int, level ServiceLevel) []Plan {
	if gap <= 0 {
		return nil
	}
	days := 7.0
	reserveGain := gap
	queueGain := int(math.Ceil(float64(gap) * 0.6))
	batchGain := int(math.Ceil(float64(gap) * 0.8))
	return []Plan{
		{
			ID: "plan-reserve", Kind: "reserve", Title: "预留扩容",
			Model: model, CapacityGain: reserveGain, QuotaAfter: quota + reserveGain,
			Cost:     math.Round(float64(reserveGain)*reserveCostPerConcDay*days*100) / 100,
			Currency: "CNY",
			Tradeoff: "全额预留缺口容量，体验最佳，成本最高。",
		},
		{
			ID: "plan-queue", Kind: "queue", Title: "排队缓冲",
			Model: model, CapacityGain: queueGain, QuotaAfter: quota + queueGain,
			Cost:     math.Round(float64(queueGain)*queueCostPerConcDay*days*100) / 100,
			Currency: "CNY",
			Tradeoff: "只补 60% 缺口，其余排队吸收，成本最低但高峰有等待。",
		},
		{
			ID: "plan-batch", Kind: "batch", Title: "分批执行",
			Model: model, CapacityGain: batchGain, QuotaAfter: quota + batchGain,
			Cost:     math.Round(float64(batchGain)*batchCostPerConcDay*days*100) / 100,
			Currency: "CNY",
			Tradeoff: "补 80% 缺口，剩余任务错峰分批，成本与时延折中。",
		},
	}
}
