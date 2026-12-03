# ImpactTrace

文档来源变更追踪与缓存清理的本地服务。全部业务逻辑使用 Go 1.24 标准库，不依赖外部框架、数据库或模型服务。

## 启动

```bash
go run ./cmd/server -addr :8080 -data ./data
```

打开：

- `http://localhost:8080/`：文档、已发布答案和来源失效状态。
- `http://localhost:8080/answers/answer-pricing`：答案详情与重生成入口。
- `http://localhost:8080/cleanup`：运行查询、缓存保护、清理批次和恢复入口。

数据目录为空时会写入一套演示数据。使用 `-seed=false` 可关闭演示数据。运行中修改会立即回写到 JSON 文件。

## 数据文件

`-data` 目录包含：

- `documents.json`、`chunks.json`、`citations.json`、`answers.json`
- `caches.json`
- `running_queries.json`
- `cleanup_snapshots.json`

写入采用临时文件加原子重命名，避免进程中断产生半个 JSON 文件。

## 文档变更影响追踪

删除：

```bash
curl -X POST http://localhost:8080/api/documents/doc-pricing/delete
```

替换：

```bash
curl -X PUT http://localhost:8080/api/documents/doc-pricing \
  -H 'Content-Type: application/json' \
  -d '{"title":"企业版计费说明 v2","content":"按席位计费。\n\n折扣规则已更新。"}'
```

返回的 `impact` 报告依次列出受影响的分片、引用快照、生成答案、结论判定和过期缓存键。替换会退役旧分片并生成新版本分片。

已发布答案不会被删除。若答案依赖失效快照，它仍保留 `published` 状态，同时设置 `source_invalid`、`invalid_reason`、`invalidated_at` 并返回 `regenerate_path`。受影响的单条结论标记为 `source_invalid`。

结论判定由 `internal/impact` 中的本地 mock 完成：结论只要引用任一失效快照，就判定为来源失效；不访问网络或外部模型。

## 缓存清理与恢复

发起清理，每批最多 2 条：

```bash
curl -X POST http://localhost:8080/api/cleanup \
  -H 'Content-Type: application/json' \
  -d '{"batch_size":2}'
```

每批删除前都会重新扫描 `running_queries.json`。若运行中的查询通过 `cache_keys` 引用缓存键或缓存 ID，该缓存会进入 `protected_keys` 并跳过删除。查询结束后可继续续跑：

```bash
curl -X POST http://localhost:8080/api/cleanup/<job-id>/resume \
  -H 'Content-Type: application/json' \
  -d '{"batch_size":2}'
```

清理任务会保存全部候选缓存快照和每批记录。清理完成后可按批恢复：

```bash
curl -X POST http://localhost:8080/api/cleanup/<job-id>/restore \
  -H 'Content-Type: application/json' \
  -d '{"batch_size":2}'
```

恢复过程中任务状态为 `restoring`；全部快照条目恢复后变为 `restored`。如果键已存在，则保留现有缓存并跳过覆盖。

## 查询与答案

运行查询：

```bash
curl -X POST http://localhost:8080/api/queries \
  -H 'Content-Type: application/json' \
  -d '{"text":"查询折扣","cache_keys":["answer:pricing:v1:seat"]}'
```

结束查询：

```bash
curl -X POST http://localhost:8080/api/queries/<query-id>/finish
```

创建重生成草稿：

```bash
curl -X POST http://localhost:8080/api/answers/<answer-id>/regenerate
```

完整状态可通过 `GET /api/state` 获取。清理页由服务端 HTML 输出，不依赖前端构建流程。

## 验证

```bash
go test ./...
go vet ./...
```

测试覆盖：删除/替换影响追踪、已发布答案保留、本地 mock 结论判定、运行查询清理保护、清理续跑、分批恢复、JSON 持久化和页面输出。
