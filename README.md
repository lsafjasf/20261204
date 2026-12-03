# 检索配置实验服务

一个仅使用 Go 1.24 标准库的知识问答检索实验服务。它把同一问题按用户比例分配到 A/B 两组检索配置，记录证据覆盖、回答质量与成本，并把会话、版本和全部样本同步到 JSON 文件。

## 功能

- 用户标识经 SHA-256 哈希后落入 0–99 桶，默认按 50/50 分流，不依赖随机内存状态。
- 会话首次分配后固定实验组；服务重启、切换配置版本都不会改变会话分组。
- 每个配置版本独立留存结果，新版本只追加样本，旧版本结果可继续回读。
- 本地 mock 语料完成检索，产出证据列表、证据覆盖率、质量分、token、成本与延迟。
- 每组少于 30 条样本时只显示“样本不足”，不会判定优劣；样本达标后使用 95% 置信区间比较。
- 每次会话创建、样本写入、版本切换都会原子替换 JSON 文件，页面可回读报告、历史版本和结果明细。

## 启动

```bash
go run ./cmd/server
```

打开 <http://localhost:8080>。默认数据文件为 `data/experiments.json`。

```bash
go run ./cmd/server -addr :9090 -data /tmp/retrieval-experiment.json
```

也支持环境变量 `ADDR` 和 `EXPERIMENT_DATA`。服务没有第三方依赖，页面资源通过 `go:embed` 打进二进制。

## 实验规则

1. `POST /api/session` 创建或恢复会话。服务器用 HttpOnly Cookie 绑定会话，并用用户 ID 哈希决定 A/B 组。
2. `POST /api/ask` 将问题交给该会话所在组。返回当前会话的样本与当前版本报告。
3. `POST /api/versions` 创建并切换独立配置版本。旧版本结果仍保存在 JSON 和回读接口中。
4. `GET /api/experiment?version=v1` 回读指定版本的报告、样本和版本列表。
5. `GET /api/export` 下载完整 JSON。

样本判定顺序为：先检查两组是否都达到 30 条；未达到时禁止任何组被判为胜出。达标后优先比较回答质量的 95% 置信区间，质量不显著时再检查成本区间，否则返回“暂不判定优劣”。

## 开发与验证

```bash
go test ./...
go vet ./...
```

主要代码：

- `internal/experiment/store.go`：会话、版本、原子 JSON 持久化与回读。
- `internal/experiment/mock.go`：本地检索 mock 与质量/成本样本。
- `internal/experiment/stats.go`：样本门槛、均值和置信区间判定。
- `internal/httpapi/server.go`：标准库 HTTP API 与页面托管。
- `internal/httpapi/assets/`：实验台页面。
