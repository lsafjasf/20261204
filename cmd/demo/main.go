package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"compensation/internal/saga"
	"compensation/internal/web"
)

func main() {
	planDir := flag.String("plans", "artifacts/plans", "directory for compensation plan JSON files")
	addr := flag.String("addr", ":8080", "HTTP address for the maintenance UI")
	orderID := flag.String("order", "ORD-20261204-001", "demo order id")
	flag.Parse()

	absDir, err := filepath.Abs(*planDir)
	must(err)

	plan, rt, err := runFailureAndCompensate(absDir, *orderID)
	if err != nil {
		log.Fatalf("demo failed: %v", err)
	}

	printSummary(rt, plan)

	store, err := saga.NewStore(absDir)
	must(err)
	srv, err := web.NewServer(store)
	must(err)

	fmt.Printf("\n维护页已启动: http://localhost%s\n", *addr)
	fmt.Printf("  计划列表      http://localhost%s/\n", *addr)
	fmt.Printf("  不可逆步骤页  http://localhost%s/irreversible\n", *addr)
	fmt.Printf("  计划 JSON     http://localhost%s/plans/%s/json\n", *addr, plan.ID)
	fmt.Printf("JSON 文件: %s\n\n", filepath.Join(absDir, plan.ID+".json"))
	if err := http.ListenAndServe(*addr, srv.Routes()); err != nil {
		log.Fatal(err)
	}
}

func runFailureAndCompensate(dir, orderID string) (*saga.Plan, *saga.MockRuntime, error) {
	rt := saga.NewMockRuntime()
	steps, err := saga.BuildOrderScenario(rt, orderID)
	if err != nil {
		return nil, nil, err
	}

	fmt.Println("== 1. 正向执行计划（步骤 6 注入故障） ==")
	exec := (&saga.Executor{Runtime: rt}).Run(steps)
	for _, r := range exec.Results {
		line := fmt.Sprintf("   %s %-18s %s", r.Step.ID, r.Step.Tool, r.Status)
		if r.Error != "" {
			line += " -> " + r.Error
		}
		fmt.Println(line)
	}
	if exec.FailedAt == "" {
		return nil, nil, fmt.Errorf("expected a failure but the run succeeded")
	}

	fmt.Println("\n== 2. 基于已完成步骤生成补偿计划（不重放原计划） ==")
	planner := &saga.Planner{Policy: saga.NewMockPolicy()}
	plan, err := planner.Build("订单 "+orderID+" 失败补偿", exec)
	if err != nil {
		return nil, nil, err
	}
	for _, c := range plan.Compensations {
		fmt.Printf("   [可逆] %s 回滚工具=%-18s 新键=%s 原键=%s\n",
			c.StepID, c.Tool, c.CompensationKey, c.OriginalIdempotencyKey)
	}
	for _, m := range plan.ManualItems {
		fmt.Printf("   [不可逆] %s 工具=%-18s 建议=%s\n", m.StepID, m.Tool, m.Advice)
	}

	store, err := saga.NewStore(dir)
	if err != nil {
		return nil, nil, err
	}
	if err := store.Save(plan); err != nil {
		return nil, nil, err
	}

	fmt.Println("\n== 3. 使用新幂等键执行自动补偿 ==")
	runner := &saga.Runner{Runtime: rt}
	if err := runner.Apply(plan); err != nil {
		return nil, nil, err
	}
	for _, c := range plan.Compensations {
		fmt.Printf("   %s %s -> %s\n", c.StepID, c.Tool, c.Status)
	}
	if err := store.Save(plan); err != nil {
		return nil, nil, err
	}

	fmt.Println("\n== 4. 再次执行同一补偿计划，验证无重复副作用 ==")
	if err := runner.Apply(plan); err != nil {
		return nil, nil, err
	}
	for _, c := range plan.Compensations {
		fmt.Printf("   %s %s -> %s\n", c.StepID, c.Tool, c.Status)
	}
	if err := store.Save(plan); err != nil {
		return nil, nil, err
	}

	return plan, rt, nil
}

func printSummary(rt *saga.MockRuntime, plan *saga.Plan) {
	fmt.Println("\n== 5. Mock 运行时副作用台账（DUP-SKIP 表示幂等拦截） ==")
	fmt.Print(saga.PrintSideEffects(rt.Effects()))

	reversible, irreversible := 0, len(plan.ManualItems)
	for _, c := range plan.Compensations {
		if c.Status == "compensated" {
			reversible++
		}
	}
	fmt.Printf("\n结论: 可逆步骤 %d 个已自动补偿; 不可逆步骤 %d 个需人工维护; 失败链 %d 条已原样保留\n",
		reversible, irreversible, len(plan.FailureChain))

	if len(plan.FailureChain) > 0 {
		fc := plan.FailureChain[0]
		fmt.Printf("原失败链: step=%s tool=%s 原键=%s error=%q\n",
			fc.StepID, fc.Tool, fc.IdempotencyKey, fc.Error)
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
