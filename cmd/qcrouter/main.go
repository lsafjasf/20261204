// qcrouter 是质量与成本路由模拟器 Web 服务，仅使用 Go 1.24 标准库。
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"time"

	"qcrouter/internal/domain"
	"qcrouter/internal/mock"
	"qcrouter/internal/samples"
	"qcrouter/internal/service"
	"qcrouter/internal/sim"
	"qcrouter/internal/store"
	"qcrouter/internal/web"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP 监听地址")
	dataDir := flag.String("data", "data", "运行数据目录（策略/快照/影子结果）")
	samplePath := flag.String("samples", "testdata/samples.json", "历史样例 JSON 路径")
	mockMode := flag.String("mock", "local", "模型通过率/费用接入方式：local | http")
	mockURL := flag.String("mock-url", "", "mock=http 时的本地 mock 服务地址")
	mockServe := flag.Bool("mock-serve", false, "同时在独立端口暴露本地 mock HTTP 接口")
	mockAddr := flag.String("mock-addr", ":9090", "本地 mock HTTP 监听地址")
	flag.Parse()

	sampleSet, err := samples.Load(*samplePath)
	if err != nil {
		log.Fatalf("加载历史样例失败: %v", err)
	}

	local := mock.NewLocalProvider()
	var provider mock.Provider = local
	if *mockMode == "http" {
		if *mockURL == "" {
			log.Fatal("mock=http 时必须通过 -mock-url 指定本地 mock 地址")
		}
		provider = mock.NewHTTPProvider(*mockURL)
	}
	if *mockServe {
		go func() {
			log.Printf("本地 mock HTTP 接口监听 %s", *mockAddr)
			if err := http.ListenAndServe(*mockAddr, mock.NewHTTPHandler(local)); err != nil {
				log.Fatalf("mock HTTP 服务退出: %v", err)
			}
		}()
	}

	engine, err := sim.New(provider)
	if err != nil {
		if *mockMode == "http" {
			if err := waitForMock(provider); err != nil {
				log.Fatalf("等待本地 mock 就绪失败: %v", err)
			}
			engine, err = sim.New(provider)
		}
		if err != nil {
			log.Fatalf("初始化模拟引擎失败: %v", err)
		}
	}
	strategyStore, err := store.NewStrategyStore(*dataDir)
	if err != nil {
		log.Fatalf("初始化策略存储失败: %v", err)
	}
	seedStrategies(context.Background(), strategyStore)

	svc := service.New(engine, strategyStore,
		store.NewSnapshotStore(*dataDir), store.NewShadowStore(*dataDir), sampleSet)

	log.Printf("质量与成本路由模拟器启动: http://localhost%s（mock=%s，样例=%d 条）",
		*addr, provider.Source(), len(sampleSet.Samples))
	if err := http.ListenAndServe(*addr, web.NewRouter(web.NewHandler(svc, *dataDir))); err != nil {
		log.Fatal(err)
	}
}

// waitForMock 在进程刚启动、mock HTTP 服务尚未监听时做有限次重试。
func waitForMock(provider mock.Provider) error {
	var lastErr error
	for attempt := 0; attempt < 20; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_, lastErr = provider.Models(ctx)
		cancel()
		if lastErr == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return lastErr
}

// seedStrategies 在首次启动时写入一条生产基线和一条影子策略。
func seedStrategies(ctx context.Context, s *store.StrategyStore) {
	if len(s.List()) > 0 {
		return
	}
	baseline, err := s.Create("基线-质量优先", "系统种子：生产基线", domain.KindQuality,
		domain.Thresholds{MinPassRate: 0.85, MaxLatency: 900, MaxCost: 0.05})
	if err != nil {
		log.Fatalf("种子策略失败: %v", err)
	}
	if _, err := s.Promote(baseline.ID); err != nil {
		log.Fatalf("种子策略晋升失败: %v", err)
	}
	if _, err := s.Create("候选-成本优先", "系统种子：等待影子验证", domain.KindCost,
		domain.Thresholds{MinPassRate: 0.85, MaxLatency: 900, MaxCost: 0.03}); err != nil {
		log.Fatalf("种子影子策略失败: %v", err)
	}
}
