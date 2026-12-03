package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"escsearch/internal/store"
	"escsearch/internal/strategy"
)

func main() {
	query := flag.String("query", "容器 OOMKilled 内存排查", "演示查询")
	budget := flag.Int("budget", strategy.DefaultBudget, "检索预算；调小可演示预算耗尽后的 mock 澄清")
	dataDir := flag.String("data", "data/sessions", "会话 JSON 存储目录")
	flag.Parse()

	fileStore, err := store.NewFileStore(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化存储失败: %v\n", err)
		os.Exit(1)
	}
	engine := strategy.NewEngine(fileStore, strategy.DefaultLevels, strategy.DefaultConfidenceGate)

	session := &strategy.Session{
		ID:             fmt.Sprintf("demo-%d", os.Getpid()),
		Query:          *query,
		Status:         strategy.StatusRunning,
		BudgetTotal:    *budget,
		BudgetLeft:     *budget,
		ConfidenceGate: strategy.DefaultConfidenceGate,
		CurrentLevel:   int(strategy.LevelBasicRecall),
		Decisions:      []strategy.Decision{},
		SeenDocs:       map[string]bool{},
	}

	if err := engine.Run(context.Background(), session); err != nil {
		fmt.Fprintf(os.Stderr, "检索失败: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("查询: %s\n", session.Query)
	fmt.Printf("最终状态: %s | 置信度: %.2f / 门槛 %.2f | 预算: 剩 %d（总 %d）\n\n",
		session.Status, session.Confidence, session.ConfidenceGate, session.BudgetLeft, session.BudgetTotal)

	for _, decision := range session.Decisions {
		fmt.Printf("L%d %s | 成本 %d | 预算 %d→%d | 置信度 %.2f\n",
			decision.Level+1, decision.LevelName, decision.Cost,
			decision.BudgetBefore, decision.BudgetAfter, decision.Confidence)
		fmt.Printf("  原因: %s\n", decision.Reason)
		for _, ev := range decision.NewEvidence {
			fmt.Printf("  + 新增证据 [%s] %s（分数 %.3f）\n", ev.DocID, ev.Title, ev.Score)
		}
		if len(decision.NewEvidence) == 0 {
			fmt.Println("  + 本级别无新增证据")
		}
		fmt.Println()
	}

	if session.Clarification != nil {
		fmt.Println("预算已达上限，本地 mock 生成澄清问题（未调用真实模型）：")
		fmt.Printf("  问题: %s\n", session.Clarification.Question)
		for i, option := range session.Clarification.Options {
			fmt.Printf("  %d. %s\n", i+1, option)
		}
	}
	fmt.Printf("\n完整决策已保存至: %s/%s.json\n", *dataDir, session.ID)
}
