// registryd 启动工具注册中心：注册工具元数据、挂载目录页接口，
// 并演示一次“协商能力 → 校验 → 执行”的完整调用链。
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"toolregistry/internal/catalog"
	"toolregistry/internal/executor"
	"toolregistry/internal/mockprobe"
	"toolregistry/internal/plan"
	"toolregistry/internal/registry"
)

func main() {
	addr := flag.String("addr", ":18080", "HTTP 监听地址")
	flag.Parse()

	reg := registry.New()
	prober := mockprobe.NewProber()

	tools := []registry.ToolDescriptor{
		{
			Name:    "weather.query",
			Version: "2.1.0",
			ParamSchema: registry.Schema{
				Type:       "object",
				Required:   []string{"city"},
				Properties: map[string]registry.Schema{"city": {Type: "string"}},
			},
			ResultSchema: registry.Schema{
				Type:       "object",
				Required:   []string{"temperature"},
				Properties: map[string]registry.Schema{"temperature": {Type: "number"}},
			},
			Scopes:             []string{"weather:read"},
			CompatibleVersions: []string{"1.0", "1.1", "2.0"},
		},
		{
			Name:    "calendar.create",
			Version: "3.0.0",
			ParamSchema: registry.Schema{
				Type:     "object",
				Required: []string{"title", "at"},
				Properties: map[string]registry.Schema{
					"title": {Type: "string"},
					"at":    {Type: "string"},
				},
			},
			ResultSchema: registry.Schema{
				Type:       "object",
				Required:   []string{"eventId"},
				Properties: map[string]registry.Schema{"eventId": {Type: "string"}},
			},
			Scopes:             []string{"calendar:write"},
			CompatibleVersions: []string{"3.0"},
		},
	}
	for _, d := range tools {
		if err := reg.Register(d); err != nil {
			log.Fatal(err)
		}
		prober.Advertise(d) // 能力探测响应由本地 mock 模拟
	}

	store := plan.NewStore("data")
	exec := executor.New(prober, store)
	exec.OnInvoke("weather.query", func(params map[string]any) (any, error) {
		return map[string]any{"temperature": 26.5}, nil
	})
	exec.OnInvoke("calendar.create", func(params map[string]any) (any, error) {
		return map[string]any{"eventId": "evt-001"}, nil
	})

	// 演示：兼容的智能体正常调用。
	agent := executor.Agent{ID: "agent-1", Version: "1.1.0", Scopes: []string{"weather:read"}}
	result, err := exec.Call(agent, "weather.query", map[string]any{"city": "上海"})
	if err != nil {
		log.Printf("调用失败: %v", err)
	} else {
		log.Printf("调用成功: %v", result)
	}

	// 演示：版本不兼容时停止执行。
	old := executor.Agent{ID: "agent-2", Version: "0.9.0", Scopes: []string{"weather:read"}}
	if _, err := exec.Call(old, "weather.query", map[string]any{"city": "北京"}); err != nil {
		log.Printf("已停止执行: %v", err)
	}

	// 演示：旧计划兼容性检查，不兼容则持久化迁移建议。
	oldPlan := plan.Plan{
		ID: "plan-001", Tool: "calendar.create", ToolVersion: "2.4.0",
		Params:    map[string]any{"title": "例会", "at": "2026-12-05T10:00:00+08:00"},
		CreatedAt: time.Now(),
	}
	if err := store.SavePlan(oldPlan); err != nil {
		log.Printf("保存计划失败: %v", err)
	}
	ok, err := exec.CheckPlan(oldPlan)
	if err != nil {
		log.Printf("检查计划失败: %v", err)
	} else if !ok {
		log.Printf("计划 %s 已不兼容，迁移建议已写入 data/migrations.json", oldPlan.ID)
	}

	fmt.Printf("工具目录页: http://%s/tools\n", *addr)
	log.Fatal(http.ListenAndServe(*addr, catalog.Handler(reg)))
}
