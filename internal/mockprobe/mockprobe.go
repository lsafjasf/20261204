// Package mockprobe 用本地 mock 模拟工具能力探测响应。
package mockprobe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"

	"toolregistry/internal/registry"
)

// Prober 是进程内的 mock 能力探测器，按工具名返回预置响应。
type Prober struct {
	mu        sync.RWMutex
	responses map[string]registry.ToolDescriptor
}

func NewProber() *Prober {
	return &Prober{responses: make(map[string]registry.ToolDescriptor)}
}

// Advertise 预置某个工具的能力探测响应。
func (p *Prober) Advertise(d registry.ToolDescriptor) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.responses[d.Name] = d
}

func (p *Prober) Probe(tool string) (registry.ToolDescriptor, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	d, ok := p.responses[tool]
	if !ok {
		return registry.ToolDescriptor{}, fmt.Errorf("mock 中不存在工具 %q 的探测响应", tool)
	}
	return d, nil
}

// Server 把 mock 探测能力暴露为本地 HTTP 接口，便于联调：
// GET /probe?tool=<name> 返回该工具的能力描述 JSON。
func (p *Prober) Server() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /probe", func(w http.ResponseWriter, r *http.Request) {
		d, err := p.Probe(r.URL.Query().Get("tool"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(d)
	})
	return httptest.NewServer(mux)
}
