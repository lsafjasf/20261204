# 外部知识源同步新鲜度服务

纯 Go 1.24 标准库实现的外部知识源同步与新鲜度管理服务（无任何第三方依赖）。

## 功能

- 同步延迟达到阈值时将知识源标记为 `stale`（不新鲜），页面与接口展示最后成功同步时间、延迟原因和受影响文档。
- 调度、延迟计算、最后成功时间、取消与并发编排全部由 Go 标准库完成（`time.Ticker`、`context`、`sync`、`net/http`）。
- 同步差异（新增/更新/删除）与补算建议由本地 mock（`internal/mock`）模拟，可通过接口注入失败、变更远端文档。
- 同步失败不会删除或损坏现有索引；恢复后的同步只补算新增和变化内容，不做全量重建；远端删除仅登记、等待确认，不删本地索引。
- 每次同步生成全局连续的任务编号，支持页面/接口手动触发，并记录触发方式（manual/scheduled）与结果。
- 受影响文档与增量补算任务通过 JSON 文件持久化，原子写入（临时文件 + rename），重启后状态保留。
- 新鲜度页面通过接口提交评估请求并展示全部状态。

## 运行

```bash
go run ./cmd/knowledge-freshness -addr :8080 -data data
```

- 仪表盘：`GET /`
- 首次启动会创建 `wiki`、`ticket` 两个演示源并完成初始同步。

## 主要接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/freshness` | 新鲜度视图（状态、最后成功时间、未解决数量） |
| POST | `/api/freshness/evaluate` | 提交一次新鲜度评估并返回最新视图 |
| GET | `/api/sources` | 知识源列表 |
| POST | `/api/sources` | 创建知识源（间隔/阈值为 duration 字符串） |
| POST | `/api/sources/{id}/sync` | 手动触发同步，返回同步任务编号 |
| GET | `/api/sources/{id}/affected` | 指定源的受影响文档 |
| GET | `/api/affected` | 全部受影响文档 |
| GET | `/api/tasks`、`/api/tasks/{id}` | 同步任务列表/详情，支持 `?source_id=` |
| GET | `/api/incremental` | 增量补算任务 |
| POST | `/api/mock/sources/{id}/fail` | 注入 N 次同步失败 |
| POST | `/api/mock/sources/{id}/recover` | 清除失败注入 |
| POST | `/api/mock/sources/{id}/docs` | 新增/更新 mock 远端文档 |
| DELETE | `/api/mock/sources/{id}/docs/{docId}` | 模拟远端删除文档 |

## 持久化文件（`-data` 目录）

- `state.json`：全量状态（源、索引、任务、受影响文档、增量任务、编号计数器）
- `sources.json`、`tasks.json`、`affected_docs.json`、`incremental_tasks.json`：对应实体的投影文件

## 代码结构

- `internal/model`：领域模型、duration JSON 适配、内容哈希
- `internal/store`：JSON 原子持久化
- `internal/mock`：模拟外部源、差异比较与补算建议
- `internal/sync`：标准库调度、新鲜度判定、同步任务编排
- `internal/server`：HTTP 接口与嵌入的新鲜度页面
- `cmd/knowledge-freshness`：入口、种子数据与优雅启停

## 测试

```bash
go test ./...
```

覆盖初始同步、失败保索引、恢复只补增量、删除不删索引、阈值标记 stale、并发触发冲突以及 HTTP 端到端持久化。
