// Package mock 提供本地 mock 执行者能力样本。
// 样本保存在同目录 capabilities.json，通过 go:embed 编入服务，
// 也可以通过 Load(path) 读取外部 mock 文件覆盖。
package mock

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	"github.com/lsafjasf/20261204/internal/model"
)

//go:embed capabilities.json
var embeddedCapabilities []byte

// Registry 是能力样本的只读注册表。
type Registry struct {
	snapshot *model.MockSnapshot
	raw      []byte
}

// Load 加载本地 mock 能力样本；path 为空时使用嵌入的 capabilities.json。
func Load(path string) (*Registry, error) {
	raw := embeddedCapabilities
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("读取 mock 能力样本 %q: %w", path, err)
		}
		raw = b
	}
	var snap model.MockSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("解析 mock 能力样本: %w", err)
	}
	if snap.Source == "" {
		snap.Source = "local-mock"
	}
	if len(snap.Agents) == 0 {
		return nil, fmt.Errorf("mock 能力样本中没有执行者")
	}
	return &Registry{snapshot: &snap, raw: append([]byte(nil), raw...)}, nil
}

// Snapshot 返回完整 mock 快照。
func (r *Registry) Snapshot() *model.MockSnapshot { return r.snapshot }

// Raw 返回 mock JSON 原始字节，用于 /mock/capabilities.json 端点。
func (r *Registry) Raw() []byte { return append([]byte(nil), r.raw...) }

// Agents 返回全部执行者样本。
func (r *Registry) Agents() []model.Agent { return r.snapshot.Agents }

// Agent 按 ID 查找执行者。
func (r *Registry) Agent(id string) (model.Agent, bool) {
	for _, a := range r.snapshot.Agents {
		if a.ID == id {
			return a, true
		}
	}
	return model.Agent{}, false
}

// TaskType 返回任务类型目录项。
func (r *Registry) TaskType(taskType string) (model.TaskTypeCatalog, bool) {
	for _, t := range r.snapshot.TaskTypes {
		if t.Type == taskType {
			return t, true
		}
	}
	return model.TaskTypeCatalog{}, false
}

// Sample 返回某执行者在某任务类型上的能力样本。
func (r *Registry) Sample(agentID, taskType string) (model.CapabilitySample, bool) {
	a, ok := r.Agent(agentID)
	if !ok {
		return model.CapabilitySample{}, false
	}
	for _, s := range a.Samples {
		if s.TaskType == taskType {
			return s, true
		}
	}
	return model.CapabilitySample{}, false
}
