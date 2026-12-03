package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"agentcancel/internal/agent"
	"agentcancel/internal/engine"
)

// paymentTool 模拟不可逆的支付接口：一旦发出，取消信号也不能撤回。
type paymentTool struct{}

func (paymentTool) Name() string       { return "payment" }
func (paymentTool) Irreversible() bool { return true }

func (paymentTool) Execute(ctx context.Context, input any) (any, error) {
	log.Printf("支付请求已发出，input=%v（忽略取消信号，等待渠道结果）", input)
	select {
	case <-time.After(400 * time.Millisecond):
	case <-ctx.Done():
	}
	return fmt.Sprintf("支付成功: %v", input), nil
}

func main() {
	dataDir := "./data"
	if len(os.Args) > 1 {
		dataDir = os.Args[1]
	}
	eng := engine.New(dataDir)

	go func() {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Printf("状态页启动失败: %v", err)
			return
		}
		mux := http.NewServeMux()
		mux.Handle("/status", eng.StatusHandler())
		log.Printf("状态页: http://%s/status", listener.Addr())
		if err := http.Serve(listener, mux); err != nil {
			log.Printf("HTTP 服务退出: %v", err)
		}
	}()

	task := &agent.Task{
		ID: "demo-task",
		Steps: []agent.Step{
			{Name: "准备参数", Run: func(ctx context.Context) error {
				log.Println("步骤1: 准备参数完成")
				return nil
			}},
			{Name: "调用支付", Tool: paymentTool{}, Input: "order-1001"},
			{Name: "发货", Run: func(ctx context.Context) error {
				log.Println("步骤3: 发货完成")
				return nil
			}},
		},
	}

	go func() {
		time.Sleep(100 * time.Millisecond)
		log.Println("用户点击取消，停止信号开始传播")
		eng.Cancel("用户主动取消")
		eng.Cancel("重复取消，应幂等")
	}()

	cp, err := eng.Run(context.Background(), task)
	if err != nil {
		if errors.Is(err, agent.ErrTaskCanceled) {
			log.Printf("任务已取消: %v", err)
		} else {
			log.Fatalf("运行失败: %v", err)
		}
	}
	log.Printf("检查点状态: state=%s lastCompleted=%d pendingRecon=%d",
		cp.State, cp.LastCompletedIndex, cp.PendingReconciliation)

	for _, id := range eng.PendingReconciliations() {
		if err := eng.Reconcile(id, "核对渠道账单，确认支付已入账"); err != nil {
			log.Printf("对账失败: %v", err)
		}
		log.Printf("对账完成: %s", id)
	}

	log.Println("从最后检查点恢复，继续未完成步骤")
	resumed, err := eng.Resume(context.Background(), task)
	if err != nil && !errors.Is(err, agent.ErrNothingToResume) {
		log.Fatalf("恢复失败: %v", err)
	}
	log.Printf("恢复后状态: state=%s lastCompleted=%d", resumed.State, resumed.LastCompletedIndex)

	log.Printf("数据文件目录: %s (checkpoint.json / irreversible_calls.json / reconciliations.json)", dataDir)
}
