package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// MockModel 是本地 mock 模型：结果从本地 JSON 文件读取，并模拟调用延迟。
type MockModel struct {
	Path    string
	Latency time.Duration
}

type mockPayload struct {
	Text string `json:"text"`
}

// Generate 实现 execFunc：每个合并组只会触发一次真实读取。
func (m MockModel) Generate(ctx context.Context, key Key) (Result, error) {
	text := fmt.Sprintf("mock reply (model=%s, perms=%s): %s", key.ModelVersion, key.Permissions, key.Prompt)
	if raw, err := os.ReadFile(m.Path); err == nil {
		var payload mockPayload
		if json.Unmarshal(raw, &payload) == nil && payload.Text != "" {
			text = payload.Text
		}
	}

	select {
	case <-time.After(m.Latency):
		return Result{Text: text}, nil
	case <-ctx.Done():
		// 仅当所有参与者都离开时才会走到这里。
		return Result{}, ctx.Err()
	}
}
