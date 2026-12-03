package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 权重来源。
const (
	WeightSourceDefault = "default"    // 系统默认权重
	WeightSourceManual  = "manual"     // 页面手动输入
	WeightSourcePreset  = "preset"     // 预设方案
	WeightSourceQuery   = "query-param" // URL / 请求参数覆盖
)

// RankingEntry 一次融合排序的完整记录。
type RankingEntry struct {
	ID           string        `json:"id"`
	Tenant       string        `json:"tenant"`
	IndexVersion string        `json:"indexVersion"`
	Query        string        `json:"query"`
	Weights      Weights       `json:"weights"`
	WeightSource string        `json:"weightSource"`
	Results      []FusedResult `json:"results"`
	Superseded   bool          `json:"superseded"` // 同 (租户,版本,查询) 出现新排名时旧记录置 true，但保留以便比较
	CreatedAt    time.Time     `json:"createdAt"`
}

// WeightRecord 记录一次权重及其来源。
type WeightRecord struct {
	Tenant       string    `json:"tenant"`
	IndexVersion string    `json:"indexVersion"`
	Weights      Weights   `json:"weights"`
	Source       string    `json:"source"`
	CreatedAt    time.Time `json:"createdAt"`
}

type storeData struct {
	Rankings []RankingEntry `json:"rankings"`
	Weights  []WeightRecord `json:"weights"`
}

// Store 负责排名与权重的校验、保存与 JSON 落盘。
type Store struct {
	mu   sync.RWMutex
	path string
	data storeData
	seq  int
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
		}
	}
	s.seq = len(s.data.Rankings)
	return s, nil
}

// validateRanking 校验排名记录：权重合法、结果得分有限且有序。
func validateRanking(e RankingEntry) error {
	if e.Tenant == "" || e.IndexVersion == "" {
		return fmt.Errorf("租户与索引版本不能为空")
	}
	if err := e.Weights.Validate(); err != nil {
		return err
	}
	prev := math.Inf(1)
	for i, r := range e.Results {
		if math.IsNaN(r.FusedScore) || math.IsInf(r.FusedScore, 0) {
			return fmt.Errorf("第 %d 条结果得分非法", i)
		}
		if r.FusedScore > prev {
			return fmt.Errorf("排名结果未按融合得分降序排列")
		}
		prev = r.FusedScore
	}
	return nil
}

// SaveRanking 校验后保存排名；同 (租户,版本,查询) 的旧排名标记为已取代但保留。
func (s *Store) SaveRanking(e RankingEntry) error {
	if err := validateRanking(e); err != nil {
		return fmt.Errorf("排名校验失败: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Rankings {
		r := &s.data.Rankings[i]
		if r.Tenant == e.Tenant && r.IndexVersion == e.IndexVersion && r.Query == e.Query && !r.Superseded {
			r.Superseded = true
		}
	}
	s.seq++
	e.ID = fmt.Sprintf("rk-%06d", s.seq)
	s.data.Rankings = append(s.data.Rankings, e)
	return s.persistLocked()
}

// SaveWeights 校验后记录权重及其来源。
func (s *Store) SaveWeights(rec WeightRecord) error {
	if err := rec.Weights.Validate(); err != nil {
		return fmt.Errorf("权重校验失败: %w", err)
	}
	switch rec.Source {
	case WeightSourceDefault, WeightSourceManual, WeightSourcePreset, WeightSourceQuery:
	default:
		return fmt.Errorf("未知权重来源: %s", rec.Source)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Weights = append(s.data.Weights, rec)
	return s.persistLocked()
}

// Rankings 回读排名历史，可按租户与索引版本过滤（排序页使用）。
func (s *Store) Rankings(tenant, indexVersion string) []RankingEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []RankingEntry{}
	for i := len(s.data.Rankings) - 1; i >= 0; i-- {
		r := s.data.Rankings[i]
		if tenant != "" && r.Tenant != tenant {
			continue
		}
		if indexVersion != "" && r.IndexVersion != indexVersion {
			continue
		}
		out = append(out, r)
	}
	return out
}

// persistLocked 原子写 JSON 文件（临时文件 + rename）。
func (s *Store) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
