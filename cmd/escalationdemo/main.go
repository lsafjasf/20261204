// Command escalationdemo 运行“智能体权限不足 -> 提权申请 -> 审批 -> 任务级授权
// -> 任务结束自动回收 -> JSON 留痕”的端到端演示，并启动审批页。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"escalation/internal/escalation"
	"escalation/internal/web"
)

func main() {
	addr := flag.String("addr", ":8080", "审批页 HTTP 监听地址；传空串则只跑流程不启动服务")
	dataDir := flag.String("data", "data", "审计 JSON 文件所在目录")
	taskID := flag.String("task", "TASK-20261204-UID4-0054", "当前任务 ID（权限严格绑定该任务）")
	agentID := flag.String("agent", "brief-agent", "发起提权的智能体 ID")
	autoApprove := flag.Bool("auto-approve", true, "演示自动经审批页 API 批准；false 时等待人工在页面审批")
	approveDelay := flag.Duration("approve-delay", 700*time.Millisecond, "自动批准前等待时间，便于观察待审批状态")
	flag.Parse()

	log.SetFlags(log.Ltime | log.Lmsgprefix)
	absData, err := filepath.Abs(*dataDir)
	must(err)

	clock := escalation.SystemClock{}
	audit, err := escalation.NewAuditStore(absData)
	must(err)
	auth := escalation.NewMockAuthority(clock)
	svc := escalation.NewService(auth, audit, clock)

	pageServer, err := web.New(svc)
	must(err)
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           pageServer.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	baseURL := "http://localhost" + *addr
	if *addr != "" {
		go func() {
			log.Printf("审批页已启动: %s/", baseURL)
			if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("HTTP 服务失败: %v", err)
			}
		}()
		if err := waitForHealthz(baseURL + "/healthz"); err != nil {
			log.Fatalf("审批页未就绪: %v", err)
		}
	}

	reaperCtx, cancelReaper := context.WithCancel(ctx)
	defer cancelReaper()
	go svc.StartReaper(reaperCtx, 5*time.Second)

	cfg := escalation.ScenarioConfig{
		TaskID:       *taskID,
		AgentID:      *agentID,
		AutoApprove:  *autoApprove,
		ApproveDelay: *approveDelay,
		Output:       os.Stdout,
	}
	switch {
	case *autoApprove && *addr != "":
		// 自动审批走真实审批页 JSON API，与人工点击“批准”是同一条路径。
		cfg.Approver = httpApprover(baseURL)
	case *autoApprove:
		cfg.Approver = func(approveCtx context.Context, id string) error {
			_, err := svc.Approve(id, escalation.DecisionInput{
				DecidedBy: "demo-auto-reviewer",
				Note:      "本地演示自动批准：按最小范围与最短期限授权，任务结束自动回收",
			})
			return err
		}
	}

	fmt.Println("============================================================")
	fmt.Println(" 智能体提权申请与任务级权限回收演示")
	fmt.Println(" Go 1.24 标准库 · 本地 mock 权限供给 · 无第三方依赖")
	fmt.Println("============================================================")

	result, err := escalation.RunScenario(ctx, svc, cfg)
	if err != nil {
		log.Fatalf("演示场景失败: %v", err)
	}
	printSummary(result, audit.Path())

	if *addr == "" {
		return
	}

	fmt.Println("\n审批页保持运行，可查看申请、合并保留的理由与回收结果：")
	fmt.Printf("  审批页        %s/\n", baseURL)
	fmt.Printf("  申请 JSON     %s/api/requests\n", baseURL)
	fmt.Printf("  审计 JSON     %s/api/audit\n", baseURL)
	fmt.Printf("  审计文件      %s\n", audit.Path())
	fmt.Println("按 Ctrl+C 退出（任务权限已在任务结束时自动回收）。")

	<-ctx.Done()
	fmt.Println("\n收到退出信号，正在关闭 HTTP 服务……")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP 关闭异常: %v", err)
	}
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func waitForHealthz(url string) error {
	client := &http.Client{Timeout: 200 * time.Millisecond}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errors.New("healthz 探测超时")
}

// httpApprover 通过审批页 API 执行批准，模拟审批人在页面上点击批准。
func httpApprover(baseURL string) func(context.Context, string) error {
	return func(ctx context.Context, requestID string) error {
		payload := map[string]string{
			"decided_by": "审批员·林岚",
			"note":       "同意：仅限当前任务读取上述两份指定资源，最短期限 10m；任务结束自动回收，重复申请的新理由已留痕。",
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			baseURL+"/api/requests/"+requestID+"/approve", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("审批 API 返回 HTTP %d: %s", resp.StatusCode, string(raw))
		}
		return nil
	}
}

func printSummary(result *escalation.ScenarioResult, auditPath string) {
	fmt.Println("\n-------------------- 演示结果汇总 --------------------")
	if result.Request != nil {
		fmt.Printf("提权申请: %s（状态=%s，合并重复 %d 次，理由 %d 条，授权=%s）\n",
			result.Request.ID, result.Request.Status, result.Request.MergeCount,
			len(result.Request.Reasons), result.Request.GrantID)
	}
	fmt.Printf("目标动作执行: 读取 %d 份 mock 受控资源成功\n", len(result.Resources))
	fmt.Printf("跨任务隔离: 其他任务被拒绝 = %v；任务结束回收后复检被拒绝 = %v\n",
		result.OtherTaskDenied, result.PostRevokeDenied)
	if result.Revocation != nil {
		fmt.Printf("回收结果: %s trigger=%s result=%s（回收 %d / 过期 %d / 失败 %d）\n",
			result.Revocation.ID, result.Revocation.Trigger, result.Revocation.Result,
			result.Revocation.RevokedCount, result.Revocation.ExpiredCount, result.Revocation.FailedCount)
	}
	fmt.Printf("JSON 审计文件: %s（重复理由 %d 条）\n", auditPath, result.DuplicateCount)
}
