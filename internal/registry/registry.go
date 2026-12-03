package registry

import (
	"fmt"
	"sort"
	"sync"
)

// ToolDescriptor 是注册中心保存的工具元数据：
// 参数 Schema、返回 Schema、权限范围与兼容版本。
type ToolDescriptor struct {
	Name               string   `json:"name"`
	Version            string   `json:"version"`
	ParamSchema        Schema   `json:"paramSchema"`
	ResultSchema       Schema   `json:"resultSchema"`
	Scopes             []string `json:"scopes"`
	CompatibleVersions []string `json:"compatibleVersions"`
}

// Registry 是并发安全的内存工具注册中心。
type Registry struct {
	mu    sync.RWMutex
	tools map[string]ToolDescriptor
}

func New() *Registry {
	return &Registry{tools: make(map[string]ToolDescriptor)}
}

func (r *Registry) Register(d ToolDescriptor) error {
	if d.Name == "" {
		return fmt.Errorf("工具名不能为空")
	}
	if _, err := ParseVersion(d.Version); err != nil {
		return fmt.Errorf("注册 %s 失败: %w", d.Name, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[d.Name] = d
	return nil
}

func (r *Registry) Get(name string) (ToolDescriptor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.tools[name]
	return d, ok
}

// List 按名称排序返回全部工具描述。
func (r *Registry) List() []ToolDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ToolDescriptor, 0, len(r.tools))
	for _, d := range r.tools {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
