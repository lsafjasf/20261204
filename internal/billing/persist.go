package billing

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Envelope 是写入 JSON 文件的顶层结构。
type Envelope struct {
	GeneratedAt string   `json:"generated_at"`
	RecordCount int      `json:"record_count"`
	Records     []Record `json:"records"`
}

// WriteJSON 把账本快照写入指定 JSON 文件，目录会自动创建。
func WriteJSON(path string, generatedAt string, records []Record) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	payload := Envelope{
		GeneratedAt: generatedAt,
		RecordCount: len(records),
		Records:     records,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

// ReadJSON 读回账本 JSON，主要供测试与审计核对使用。
func ReadJSON(path string) (Envelope, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Envelope{}, err
	}
	var envelope Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}
