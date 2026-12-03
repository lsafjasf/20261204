package executor

import (
	"errors"
	"testing"
	"time"

	"toolregistry/internal/mockprobe"
	"toolregistry/internal/plan"
	"toolregistry/internal/registry"
)

func setup(t *testing.T) (*Executor, *plan.Store) {
	t.Helper()
	prober := mockprobe.NewProber()
	prober.Advertise(registry.ToolDescriptor{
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
		CompatibleVersions: []string{"1.0", "1.1"},
	})
	store := plan.NewStore(t.TempDir())
	return New(prober, store), store
}

func TestCallSuccess(t *testing.T) {
	exec, _ := setup(t)
	exec.OnInvoke("weather.query", func(params map[string]any) (any, error) {
		return map[string]any{"temperature": 26.5}, nil
	})
	agent := Agent{ID: "a1", Version: "1.1.0", Scopes: []string{"weather:read"}}
	got, err := exec.Call(agent, "weather.query", map[string]any{"city": "上海"})
	if err != nil {
		t.Fatalf("Call err = %v", err)
	}
	if got.(map[string]any)["temperature"] != 26.5 {
		t.Fatalf("unexpected result: %v", got)
	}
}

func TestCallStopsWhenIncompatible(t *testing.T) {
	exec, _ := setup(t)
	invoked := false
	exec.OnInvoke("weather.query", func(params map[string]any) (any, error) {
		invoked = true
		return nil, nil
	})
	agent := Agent{ID: "a2", Version: "0.9.0", Scopes: []string{"weather:read"}}
	_, err := exec.Call(agent, "weather.query", map[string]any{"city": "北京"})
	if !errors.Is(err, ErrIncompatible) {
		t.Fatalf("期望 ErrIncompatible，得到 %v", err)
	}
	if invoked {
		t.Fatal("不兼容时不应触发 Invoker")
	}
}

func TestCallRejectsBadParams(t *testing.T) {
	exec, _ := setup(t)
	exec.OnInvoke("weather.query", func(params map[string]any) (any, error) {
		return map[string]any{"temperature": 1.0}, nil
	})
	agent := Agent{ID: "a3", Version: "1.0.0", Scopes: []string{"weather:read"}}
	if _, err := exec.Call(agent, "weather.query", map[string]any{}); err == nil {
		t.Fatal("缺少必填参数时应报错")
	}
}

func TestCheckPlanWritesMigration(t *testing.T) {
	exec, store := setup(t)
	p := plan.Plan{
		ID: "p1", Tool: "weather.query", ToolVersion: "0.8.0",
		Params: map[string]any{"city": "广州"}, CreatedAt: time.Now(),
	}
	ok, err := exec.CheckPlan(p)
	if err != nil {
		t.Fatalf("CheckPlan err = %v", err)
	}
	if ok {
		t.Fatal("旧版本计划应判定为不兼容")
	}
	ms, err := store.Migrations()
	if err != nil {
		t.Fatalf("Migrations err = %v", err)
	}
	if len(ms) != 1 || ms[0].PlanID != "p1" || ms[0].ToVersion != "2.1.0" {
		t.Fatalf("迁移建议未正确持久化: %+v", ms)
	}
}

func TestCheckPlanCompatible(t *testing.T) {
	exec, store := setup(t)
	p := plan.Plan{ID: "p2", Tool: "weather.query", ToolVersion: "1.0.2"}
	ok, err := exec.CheckPlan(p)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	ms, _ := store.Migrations()
	if len(ms) != 0 {
		t.Fatalf("兼容计划不应产生迁移建议: %+v", ms)
	}
}
