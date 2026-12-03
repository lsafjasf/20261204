package samples

import (
	"encoding/json"
	"fmt"
	"os"

	"qcrouter/internal/domain"
)

// Set 是带来源信息的一组历史样例。
type Set struct {
	Source  string          `json:"source"`
	Version string          `json:"version"`
	Samples []domain.Sample `json:"samples"`
}

// Load 从 JSON 文件读取历史样例。
func Load(path string) (Set, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Set{}, err
	}
	var set Set
	if err := json.Unmarshal(data, &set); err != nil {
		return Set{}, fmt.Errorf("解析样例文件 %s: %w", path, err)
	}
	return set, nil
}

// Save 把样例集写回 JSON 文件（供 gendata 使用）。
func Save(path string, set Set) error {
	data, err := json.MarshalIndent(set, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
