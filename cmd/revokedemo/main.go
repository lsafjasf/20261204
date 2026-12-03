// Command revokedemo 运行“AI 附件引用三层查找 -> 撤销阻断 -> 最小审计标识 ->
// 运行任务延迟清理 -> mock 理由重新授权 -> 任务结束清理 -> 证据链校验 -> JSON 同步”
// 的端到端演示，并启动引用页 HTTP 服务（Go 1.24 标准库，零第三方依赖）。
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

	"attachrevoke/internal/revoke"
	"attachrevoke/internal/web"
)

func main() {
	addr := flag.String("addr", ":18057", "引用页 HTTP 监听地址；传空串则只跑闭环流程不启动服务")
	dataDir := flag.String("data", "data", "JSON 证据/审计文件与 mock 附件块所在目录")
	auto := flag.Bool("auto", true, "自动执行撤销/重新授权/任务结束；false 时仅播种并等待在引用页人工操作")
	flag.Parse()

	log.SetFlags(log.Ltime | log.Lmsgprefix)
	absData, err := filepath.Abs(*dataDir)
	must(err)

	svc, err := revoke.NewService(absData, revoke.SystemClock{})
	must(err)
	if _, err := svc.SeedDemoWorld(); err != nil {
		log.Fatalf("播种演示世界失败: %v", err)
	}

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
			log.Printf("引用页已启动: %s/references/%s", baseURL, revoke.DemoAttachmentID)
			if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("HTTP 服务失败: %v", err)
			}
		}()
		if err := waitForHealthz(baseURL + "/healthz"); err != nil {
			log.Fatalf("引用页未就绪: %v", err)
		}
	}

	cfg := revoke.ScenarioConfig{Output: os.Stdout, Auto: *auto}
	if *auto && *addr != "" {
		// 自动脚本走真实 HTTP JSON API，与页面表单/按钮是同一批服务路径。
		cfg.Revoke = httpRevoke(baseURL)
		cfg.Reauthorize = httpReauthorize(baseURL)
		cfg.FinishTask = httpFinishTask(baseURL)
	}

	fmt.Println("============================================================")
	fmt.Println(" AI 附件引用撤销演示（uid4-0057）")
	fmt.Println(" Go 1.24 标准库服务 · 三层引用查找 · 本地 mock 恢复理由")
	fmt.Println(" 撤权证据链 + 最小审计标识 + 延迟清理同步 JSON · 零第三方依赖")
	fmt.Println("============================================================")

	result, err := revoke.RunScenario(ctx, svc, cfg)
	if err != nil {
		log.Fatalf("演示场景失败: %v", err)
	}
	printSummary(result, svc)

	if *addr == "" {
		return
	}
	fmt.Println("\n引用页保持运行，可查看引用图谱、撤权证据链与 JSON 同步记录：")
	fmt.Printf("  引用页        %s/references/%s\n", baseURL, revoke.DemoAttachmentID)
	fmt.Printf("  附件 JSON     %s/api/attachments/%s\n", baseURL, revoke.DemoAttachmentID)
	fmt.Printf("  审计 JSON     %s/api/audit（文件 %s）\n", baseURL, svc.AuditPath())
	fmt.Printf("  证据链 JSON   %s/api/evidence（文件 %s）\n", baseURL, svc.EvidencePath())
	if !*auto {
		fmt.Println("  人工模式：可在页面填写原因后点击“执行撤销”“重新授权”“结束任务”。")
	}
	fmt.Println("按 Ctrl+C 退出。")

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

func doJSON(ctx context.Context, method, url string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(raw))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("解析响应失败: %w; body=%s", err, string(raw))
		}
	}
	return nil
}

func httpRevoke(baseURL string) func(context.Context, string) (*revoke.RevokeResult, error) {
	return func(ctx context.Context, attID string) (*revoke.RevokeResult, error) {
		var out revoke.RevokeResult
		err := doJSON(ctx, http.MethodPost, baseURL+"/api/attachments/"+attID+"/revoke",
			revoke.RevokeInput{Operator: revoke.DemoRevokeOperator, Reason: revoke.DemoRevokeReason}, &out)
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}

func httpReauthorize(baseURL string) func(context.Context, string) (*revoke.ReauthorizationRecord, error) {
	return func(ctx context.Context, refID string) (*revoke.ReauthorizationRecord, error) {
		var out revoke.ReauthorizationRecord
		err := doJSON(ctx, http.MethodPost, baseURL+"/api/references/"+refID+"/reauthorize",
			revoke.ReauthInput{RequestedBy: revoke.DemoReauthOperator, Hint: revoke.DemoReauthHint}, &out)
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}

func httpFinishTask(baseURL string) func(context.Context, string) (*revoke.TaskFinishResult, error) {
	return func(ctx context.Context, taskID string) (*revoke.TaskFinishResult, error) {
		var out revoke.TaskFinishResult
		err := doJSON(ctx, http.MethodPost, baseURL+"/api/tasks/"+taskID+"/finish", nil, &out)
		if err != nil {
			return nil, err
		}
		return &out, nil
	}
}

func printSummary(r *revoke.ScenarioResult, svc *revoke.Service) {
	fmt.Println("\n-------------------- 演示结果汇总 --------------------")
	fmt.Printf("三层引用查找: 共 %d 条（回答 %d / 会话 %d / 任务 %d）\n",
		len(r.Found), layerCount(r.Found, revoke.LayerAnswer),
		layerCount(r.Found, revoke.LayerSession), layerCount(r.Found, revoke.LayerTask))
	if r.Revoke != nil {
		fmt.Printf("撤销记录: %s 最小审计标识 %s 覆盖引用 %d 条\n",
			r.Revoke.ID, r.Revoke.AuditID, len(r.Revoke.ReferenceIDs))
	}
	fmt.Printf("撤销后新访问被阻止: 拒绝审计标识一致=%v\n", r.DenialAuditID != "")
	if r.RevokePending != nil {
		fmt.Printf("延迟清理: 条目 %s 状态=%s 等待任务=%v\n",
			r.RevokePending.ID, r.RevokePending.Status, r.RevokePending.WaitingTasks)
	}
	if r.Reauth != nil {
		fmt.Printf("恢复授权: %s mock 授权 %s（理由已记录，%s）\n",
			r.Reauth.ID, r.Reauth.MockAuthzID, r.Reauth.ReasonTemplate)
	}
	fmt.Printf("恢复引用读取成功=%v（%d 字节）；其他引用仍拒绝=%v；清理后复检拒绝=%v\n",
		r.RestoredReadOK, r.RestoredBytes, r.OtherRefDenied, r.PostCleanupDenied)
	if r.Finish != nil {
		fmt.Printf("任务结束清理: 已清理附件 %v；清理条目 %v\n", r.Finish.Cleaned, r.Finish.CompletedPCLs)
	}
	fmt.Printf("证据链: 完整校验=%v 事件数=%d；audit 标记=%d 清理条目=%d\n",
		r.ChainOK, r.EventCount, r.MarkerCount, r.CleanupCount)
	fmt.Printf("JSON 文件: %s\n          %s\n", svc.AuditPath(), svc.EvidencePath())
	if r.Manual {
		fmt.Println("当前为人工模式：场景停在引用查找完成，后续操作请在引用页进行。")
	}
}

func layerCount(refs []*revoke.Reference, layer revoke.Layer) int {
	n := 0
	for _, r := range refs {
		if r.Layer == layer {
			n++
		}
	}
	return n
}
