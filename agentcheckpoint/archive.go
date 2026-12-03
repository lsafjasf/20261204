package checkpoint

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Archive 负责把检查点相关数据以 JSON 文件落盘。
type Archive struct {
	Dir string
	Now func() time.Time
}

func (a Archive) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a Archive) writeJSON(name string, value any) (string, error) {
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return "", fmt.Errorf("create archive dir: %w", err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal %s: %w", name, err)
	}
	path := filepath.Join(a.Dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	return path, nil
}

func (a Archive) stamp() string {
	return a.now().UTC().Format("20060102T150405.000000000")
}

// SaveOriginal 归档原始检查点（压缩失败或版本不兼容时保留它）。
func (a Archive) SaveOriginal(cp Checkpoint, reason string) (string, error) {
	record := map[string]any{
		"archived_at": a.now().UTC(),
		"reason":      reason,
		"checkpoint":  cp,
	}
	return a.writeJSON(fmt.Sprintf("original-%s-%s.json", cp.ID, a.stamp()), record)
}

// SaveIncompatible 归档版本不兼容的检查点及错误信息。
func (a Archive) SaveIncompatible(cp Checkpoint, versionErr error) (string, error) {
	record := map[string]any{
		"archived_at": a.now().UTC(),
		"reason":      "incompatible_version",
		"error":       versionErr.Error(),
		"checkpoint":  cp,
	}
	return a.writeJSON(fmt.Sprintf("incompatible-%s-%s.json", cp.ID, a.stamp()), record)
}

// SaveSummary 记录检查点摘要。
func (a Archive) SaveSummary(summary Summary) (string, error) {
	return a.writeJSON(fmt.Sprintf("summary-%s-%s.json", summary.CheckpointID, a.stamp()), summary)
}

// SaveCompressed 归档压缩后的检查点。
func (a Archive) SaveCompressed(cc CompressedCheckpoint) (string, error) {
	return a.writeJSON(fmt.Sprintf("compressed-%s-%s.json", cc.ID, a.stamp()), cc)
}
