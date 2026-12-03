package rank

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// 目录与文件布局。
const (
	DataDir      = "data"
	ArtifactsDir = "artifacts"
	MockDir      = "artifacts/mock"
	ConflictsDir = "artifacts/conflicts"

	SourcesFile  = "data/sources.json"
	ClaimsFile   = "data/claims.json"
	RulesFile    = "data/rules.json"
	ResultFile   = "artifacts/current-ranking.json"
	OverrideFile = "artifacts/overrides.json"
	ReportFile   = "artifacts/recompute-report.json"
)

func saveJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func loadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// LoadSources 读取来源配置。
func LoadSources() ([]Source, error) {
	var sources []Source
	return sources, loadJSON(SourcesFile, &sources)
}

// SaveSources 写回来源配置。
func SaveSources(sources []Source) error { return saveJSON(SourcesFile, sources) }

// LoadClaims 读取 claim 语料。
func LoadClaims() ([]Claim, error) {
	var claims []Claim
	return claims, loadJSON(ClaimsFile, &claims)
}

// LoadRules 读取权威规则（含版本号）。
func LoadRules() (Rules, error) {
	var rules Rules
	return rules, loadJSON(RulesFile, &rules)
}

// SaveRules 写回权威规则。
func SaveRules(rules Rules) error { return saveJSON(RulesFile, rules) }

// LoadResult 读取最近一次排序结果；不存在时返回 nil。
func LoadResult() (*Result, error) {
	var res Result
	err := loadJSON(ResultFile, &res)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// SaveResult 写回排序结果。
func SaveResult(res *Result) error { return saveJSON(ResultFile, res) }

// LoadOverrides 读取管理员覆盖记录；文件不存在时返回空列表。
func LoadOverrides() ([]Override, error) {
	var overrides []Override
	err := loadJSON(OverrideFile, &overrides)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return overrides, err
}

// SaveOverrides 把管理员覆盖（含理由与有效期）写进 JSON 文件。
func SaveOverrides(overrides []Override) error { return saveJSON(OverrideFile, overrides) }

// SaveReport 写回重算报告。
func SaveReport(rep *RecomputeReport) error { return saveJSON(ReportFile, rep) }

// WriteConflictPages 由结果输出每个分组的冲突结果页 JSON。
func WriteConflictPages(res *Result) error {
	if err := os.MkdirAll(ConflictsDir, 0o755); err != nil {
		return err
	}
	for _, g := range res.Groups {
		doc := ConflictPageDoc{
			GroupID:     g.ID,
			ClaimKey:    g.ClaimKey,
			RuleVersion: res.RuleVersion,
			GeneratedAt: res.GeneratedAt,
			Group:       g,
		}
		if err := saveJSON(filepath.Join(ConflictsDir, g.ID+".json"), doc); err != nil {
			return fmt.Errorf("写冲突页 %s 失败: %w", g.ID, err)
		}
	}
	return nil
}
