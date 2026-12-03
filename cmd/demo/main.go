// 演示主备模型对冲调用：两路响应均由本地 httptest mock 供给。
// 运行：go run ./cmd/demo
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"hedge/internal/billing"
	"hedge/internal/hedge"
	"hedge/internal/mockserver"
	"hedge/internal/schema"
)

const outputDir = "artifacts"

func main() {
	primary := mockserver.New(mockserver.Config{Name: "primary", Latency: 400 * time.Millisecond})
	backup := mockserver.New(mockserver.Config{Name: "backup", Latency: 30 * time.Millisecond})
	defer primary.Close()
	defer backup.Close()

	prices := map[string]billing.Price{
		"primary": {PerThousandPrompt: 2.0, PerThousandCompletion: 8.0},
		"backup":  {PerThousandPrompt: 1.5, PerThousandCompletion: 6.0},
	}
	ledger := billing.NewLedger(prices)
	client := hedge.New(hedge.Config{
		Primary:    hedge.Endpoint{Role: "primary", URL: primary.URL()},
		Backup:     hedge.Endpoint{Role: "backup", URL: backup.URL()},
		HedgeDelay: 100 * time.Millisecond,
	}, ledger)

	ctx := context.Background()

	// 场景一：主路高延迟，备用路在对冲阈值后胜出，主路被取消。
	result, err := client.Do(ctx, schema.Request{
		SchemaVersion: schema.SchemaVersion,
		RequestID:     "demo-001-hedged",
		Role:          schema.RoleStandard,
		Prompt:        "summarize the quarterly report",
	})
	if err != nil {
		fail(err)
	}
	printResult("高延迟对冲", result)

	// 场景二：带管理员权限边界的请求，两路必须遵守同一权限 Schema。
	adminResult, err := client.Do(ctx, schema.Request{
		SchemaVersion: schema.SchemaVersion,
		RequestID:     "demo-002-admin",
		Role:          schema.RoleAdmin,
		AdminOp:       true,
		Prompt:        "rotate service credentials",
	})
	if err != nil {
		fail(err)
	}
	printResult("管理员权限对冲", adminResult)

	// 资源页由 mock 返回：回查两路模型记录到的真实资源消耗。
	resourcePages := map[string]schema.ResourcePage{}
	for _, server := range []*mockserver.Server{primary, backup} {
		page, err := mockserver.FetchResourcePage(ctx, server.URL(), "")
		if err != nil {
			fail(err)
		}
		resourcePages[server.Name()] = page
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if err := billing.WriteJSON(outputDir+"/hedge-billing.json", now, ledger.Snapshot()); err != nil {
		fail(err)
	}
	if err := writeJSON(outputDir+"/resource-pages.json", resourcePages); err != nil {
		fail(err)
	}

	fmt.Printf("\n账本与胜出标记已写入 %s/hedge-billing.json\n", outputDir)
	fmt.Printf("资源页已写入 %s/resource-pages.json\n", outputDir)
}

func printResult(title string, result *hedge.Result) {
	fmt.Printf("== %s ==\n", title)
	fmt.Printf("胜出方: %s (%s), 对冲已发起: %t\n", result.Winner.Model, result.WinnerRole, result.HedgeLaunched)
	for role, outcome := range result.Branches {
		usage := schema.Usage{}
		if outcome.Usage != nil {
			usage = *outcome.Usage
		}
		fmt.Printf("  - %s: canceled=%t tokens=%d err=%v\n", role, outcome.Canceled, usage.TotalTokens, outcome.Err)
	}
}

func writeJSON(path string, value any) error {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "demo failed:", err)
	os.Exit(1)
}
