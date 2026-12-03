# 知识检索：版本时效过滤与证据留痕（Go 1.24，仅标准库）

本项目实现一个带版本治理的知识检索演示。所有时间判断、HTTP 服务、JSON 持久化与
哈希摘要均由 Go 标准库（`time`、`net/http`、`encoding/json`、`crypto/sha256` 等）完成；
版本替换判断、证据合并、片段匹配与版本目录均为本地 mock，无任何外部依赖。

## 需求与实现对照

| 需求 | 实现位置 |
| --- | --- |
| 按生效期、失效期过滤版本，支持指定查询时点回看 | `internal/knowledge/types.go` 的 `Version.EffectiveAt`（左闭右开 `[EffectiveFrom, ExpiredAt)`，仅用 `time.Time`）；`selector.go` 的 `SelectVersion` |
| 生效期、失效期、查询时点由 Go 1.24 标准库实现 | 全部基于 `time.Time`/`time.Parse`，见 `clock.go` |
| 版本替换关系由本地 mock 判断 | `catalog.go` 的 `MockReplacementDecider`（支持传递替换链、环检测） |
| 证据合并由本地 mock 构造，禁止多版本片段混入同一证据集 | `merger.go` 的 `MockEvidenceMerger`，违例返回 `ErrMixedVersions` |
| 新版本到达后只让受影响答案过期 | `registry.go` 的 `ExpireSuperseded` + `retriever.go` 的 `Ingest`，仅按文档与替换链过期，其它文档答案保持 `active` |
| 旧引用保留快照，交给 JSON 文件保存 | `snapshot.go` 的 `SnapshotStore`，写入 `data/.../snapshots/<answerID>.json`，过期不删除 |
| 历史检索落到可核对的记录 | `audit.go` 的 `AuditStore`，追加式 JSONL `audit.log.jsonl`，含证据摘要与快照路径 |
| 历史查询可按日期回看 | `Retriever.RetrieveAt` 与 HTTP `GET /api/query?q=...&date=YYYY-MM-DD` |
| 历史页面可核对 | `internal/httpapi`：`/history` 列表分页、`/records/{id}` 详情并重新计算 sha256 摘要核对 |

## 目录结构

```
cmd/knowledge-retrieval/   CLI 入口（demo / serve / query / ingest-v3 / history）
internal/knowledge/        领域核心：版本目录、选择器、证据合并、答案、快照、审计
internal/mockdata/         本地 mock 版本数据（报销制度 v1/v2/v3、安全制度 v1）
internal/httpapi/          标准库 net/http 历史页面与 JSON API
internal/app/              依赖装配
```

## 快速开始

```bash
# 完整场景演示（自动清理 data/demo 后重建）
go run ./cmd/knowledge-retrieval demo

# 启动历史检索页面
go run ./cmd/knowledge-retrieval serve -addr :8080 -dir data/demo
# 浏览器打开 http://localhost:8080/history

# 按日期回看的检索
go run ./cmd/knowledge-retrieval query -q "住宿标准 报销" -date 2025-06-01 -dir data/demo

# 模拟新版本 v3 到达
go run ./cmd/knowledge-retrieval ingest-v3 -dir data/demo

# 查看审计留痕
go run ./cmd/knowledge-retrieval history -dir data/demo
```

## HTTP 接口

- `GET /api/query?q=<文本>&date=YYYY-MM-DD`：按查询时点检索，返回答案 JSON
- `GET /history?page=N`：审计记录分页（每页 20 条）
- `GET /records/{id}`：单条记录详情、关联快照与 sha256 摘要核对结果
- `GET /answers/{id}`：答案当前状态与快照 JSON
- `GET /snapshots/{name}`：直接下载旧引用快照 JSON 文件

## 测试

```bash
go test ./...
go vet ./...
```

测试覆盖：生效区间边界、替换链版本选择、版本冲突、混合版本证据拒绝、
选择性过期、快照保留与摘要核对、JSONL 审计重载，以及 `httptest` 历史页/API。
