package main

import (
	"flag"
	"log"
	"net/http"
	"path/filepath"

	"toolstream/internal/stream"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP 监听地址")
	dataDir := flag.String("data", "data", "JSON 持久化目录（乱序片段与隔离队列）")
	seed := flag.Bool("seed", true, "启动时回放一批本地 mock 片段流")
	flag.Parse()

	reorder, err := stream.OpenReorderStore(filepath.Join(*dataDir, "reorder.json"))
	if err != nil {
		log.Fatalf("打开乱序暂存失败: %v", err)
	}
	isolate, err := stream.OpenIsolationQueue(filepath.Join(*dataDir, "isolation.json"))
	if err != nil {
		log.Fatalf("打开隔离队列失败: %v", err)
	}

	registry := stream.NewRegistry()
	schemas := stream.NewSchemaRegistry(stream.DefaultSchemas())
	assembler := stream.NewAssembler(schemas, reorder, isolate, registry)
	mock := stream.NewMockSource(assembler)

	if *seed {
		results, err := mock.RunBatch("batch-001")
		if err != nil {
			log.Fatalf("mock 回放失败: %v", err)
		}
		log.Printf("mock 回放完成: %s", stream.Summary(results))
	}

	server := stream.NewServer(registry, assembler, isolate, mock)
	log.Printf("状态页: http://localhost%s/status", *addr)
	log.Fatal(http.ListenAndServe(*addr, server.Handler()))
}
