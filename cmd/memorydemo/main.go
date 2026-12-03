package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"memoryscope/internal/memoryscope"
)

func main() {
	dataDir := flag.String("data", "./data", "JSON 数据目录")
	addr := flag.String("addr", ":8080", "HTTP 监听地址，传空则只跑演示流程")
	flag.Parse()

	ctx := context.Background()
	if err := run(ctx, *dataDir, *addr); err != nil {
		log.Fatalf("memorydemo: %v", err)
	}
}

func run(ctx context.Context, dataDir, addr string) error {
	store, err := memoryscope.NewFileStore(dataDir)
	if err != nil {
		return err
	}
	svc := memoryscope.NewService(store)

	mockPath, err := materializeMock(dataDir)
	if err != nil {
		return err
	}
	mock := memoryscope.NewLocalMock(mockPath)

	// 1) 从本地 mock 摄取候选：写入前逐条判断作用域与有效期。
	report, err := svc.IngestCandidates(ctx, mock)
	if err != nil {
		return err
	}
	printIngestReport(report)

	// 2) 同项目回答：只使用当前可用（未过期、未撤销）的记忆。
	answer, err := svc.BuildAnswer(ctx,
		memoryscope.RecallQuery{CallerProject: "project-alpha"},
		"alpha 项目当前的部署目标是什么？")
	if err != nil {
		return err
	}
	fmt.Println("\n=== 同项目回答 ===")
	fmt.Println(answer.Content)

	// 3) 跨项目召回：未授权时必须被拒绝。
	fmt.Println("=== 跨项目未授权召回 ===")
	_, err = svc.Recall(ctx, memoryscope.RecallQuery{
		CallerProject: "project-gamma",
		TargetProject: "project-beta",
	})
	if errors.Is(err, memoryscope.ErrGrantRequired) {
		fmt.Println("结果: 已拒绝：缺少有效跨项目授权")
		err = nil
	} else if err != nil {
		return err
	}

	// 4) 显式授权后再召回，并生成带使用追踪的回答。
	grant, err := svc.GrantAccess(ctx, "project-beta", "project-gamma",
		"gamma 团队协助排查 beta 故障", 2*time.Hour)
	if err != nil {
		return err
	}
	fmt.Println("\n=== 已创建跨项目授权 ===")
	fmt.Printf("授权 ID: %s（%s -> %s，%s 过期）\n",
		grant.ID, grant.SourceProject, grant.TargetProject, grant.ExpiresAt.Format(time.RFC3339))

	crossAnswer, err := svc.BuildAnswer(ctx,
		memoryscope.RecallQuery{CallerProject: "project-gamma", TargetProject: "project-beta"},
		"beta 项目的负责人是谁？")
	if err != nil {
		return err
	}
	fmt.Println("\n=== 授权后的跨项目回答 ===")
	fmt.Println(crossAnswer.Content)

	// 5) 撤销一条已入库后发现有误的记忆，并确认它不再影响回答。
	if err := svc.RevokeMemory(ctx, "cand-fact-1", "演示撤销：部署目标信息需要修正"); err != nil {
		return err
	}
	answer2, err := svc.BuildAnswer(ctx,
		memoryscope.RecallQuery{CallerProject: "project-alpha"},
		"再问一次部署目标？")
	if err != nil {
		return err
	}
	fmt.Println("=== 撤销后的同项目回答（被撤销记忆不再出现）===")
	fmt.Println(answer2.Content)

	// 6) 使用记录与面板快照：面板通过 PanelReader 接口读取。
	records, err := svc.UsageHistory(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("=== 使用记录追踪：共 %d 条 ===\n", len(records))
	for _, rec := range records {
		tag := "同项目"
		if rec.CrossProject {
			tag = "跨项目(授权 " + rec.GrantID + ")"
		}
		fmt.Printf("- 记忆 %s [%s] %s 于 %s 被使用\n",
			rec.MemoryID, rec.Scope, tag, rec.UsedAt.Format(time.RFC3339))
	}

	snapshot, err := svc.ReadPanel(ctx)
	if err != nil {
		return err
	}
	fmt.Println("\n=== 记忆面板快照（接口读取）===")
	fmt.Printf("总计 %d，可用 %d，过期 %d，已撤销 %d\n",
		snapshot.Counts.Total, snapshot.Counts.Active,
		snapshot.Counts.Expired, snapshot.Counts.Revoked)

	if addr == "" {
		return nil
	}
	server := memoryscope.NewHTTPServer(svc, svc)
	fmt.Printf("\nHTTP 面板与接口已启动: %s\n", addr)
	fmt.Println("查看面板: curl -s http://localhost" + addr + "/panel | python3 -m json.tool")
	return http.ListenAndServe(addr, server.Handler())
}

func printIngestReport(report memoryscope.IngestReport) {
	fmt.Println("=== 候选摄取报告 ===")
	fmt.Printf("接受 %d 条：\n", len(report.Accepted))
	for _, mem := range report.Accepted {
		fmt.Printf("- %s [%s/%s] 过期于 %s\n",
			mem.ID, mem.ProjectID, mem.Scope, mem.ExpiresAt.Format(time.RFC3339))
	}
	fmt.Printf("拒绝 %d 条（不得影响回答）：\n", len(report.Rejected))
	for _, rej := range report.Rejected {
		fmt.Printf("- %s: %s\n", rej.CandidateID, rej.Reason)
	}
}
