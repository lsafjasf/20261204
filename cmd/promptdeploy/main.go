// Command promptdeploy validates prompt deployment checklists and runs the
// publish/rollback gate. It only depends on the Go 1.24 standard library.
package main

import (
	"flag"
	"fmt"
	"os"
)

const usageText = `promptdeploy — 提示词部署清单工具（仅依赖 Go 标准库）

用法:
  promptdeploy validate  --manifest <manifest.json> [--registry registry.json] [--base <dir>]
  promptdeploy publish   --manifest <manifest.json> --tape <mock.json> [--operator name]
  promptdeploy rollback  --manifest <manifest.json> --tape <mock.json> [--operator name]
  promptdeploy history   [--manifest-id id]
  promptdeploy serve     [--addr :8080]

默认路径可通过环境变量覆盖:
  PROMPTDEPLOY_REGISTRY  默认 configs/registry.json
  PROMPTDEPLOY_MANIFESTS 默认 configs/manifests
  PROMPTDEPLOY_STORE     默认 deploy-store
  PROMPTDEPLOY_TAPE      默认 testdata/mock-tape.json
`

type options struct {
	registry   string
	manifests  string
	store      string
	tape       string
	base       string
	manifest   string
	operator   string
	addr       string
	manifestID string
}

func defaultOptions() options {
	return options{
		registry:  envOr("PROMPTDEPLOY_REGISTRY", "configs/registry.json"),
		manifests: envOr("PROMPTDEPLOY_MANIFESTS", "configs/manifests"),
		store:     envOr("PROMPTDEPLOY_STORE", "deploy-store"),
		tape:      envOr("PROMPTDEPLOY_TAPE", "testdata/mock-tape.json"),
		base:      envOr("PROMPTDEPLOY_BASE", "."),
		operator:  envOr("PROMPTDEPLOY_OPERATOR", "cli-operator"),
		addr:      envOr("PROMPTDEPLOY_ADDR", ":8080"),
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usageText)
		os.Exit(2)
	}
	command := os.Args[1]
	if command == "-h" || command == "--help" || command == "help" {
		fmt.Print(usageText)
		return
	}

	fs := flag.NewFlagSet(command, flag.ExitOnError)
	opts := defaultOptions()
	fs.StringVar(&opts.registry, "registry", opts.registry, "依赖注册表 JSON")
	fs.StringVar(&opts.manifests, "manifests", opts.manifests, "清单目录")
	fs.StringVar(&opts.store, "store", opts.store, "历史与回执存储目录")
	fs.StringVar(&opts.tape, "tape", opts.tape, "本地 mock 回放文件")
	fs.StringVar(&opts.base, "base", opts.base, "清单内相对路径的解析基准目录")
	fs.StringVar(&opts.manifest, "manifest", "", "清单 JSON 文件")
	fs.StringVar(&opts.operator, "operator", opts.operator, "操作人")
	fs.StringVar(&opts.addr, "addr", opts.addr, "HTTP 监听地址")
	fs.StringVar(&opts.manifestID, "manifest-id", "", "按清单 ID 过滤历史")
	if err := fs.Parse(os.Args[2:]); err != nil {
		os.Exit(2)
	}

	var err error
	switch command {
	case "validate":
		err = runValidate(opts)
	case "publish":
		err = runDeploy(opts, "publish")
	case "rollback":
		err = runDeploy(opts, "rollback")
	case "history":
		err = runHistory(opts)
	case "serve":
		err = runServe(opts)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", command, usageText)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
