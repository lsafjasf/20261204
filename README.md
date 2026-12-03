# 20261204

Repository initialized for 20261204.

## knowledgegate

基于 Go 1.24 标准库的多路知识索引路由服务（无第三方依赖）。按主题与版本
路由查询，模糊问题并行召回；索引选择排除下线索引，双索引冲突保留双方来源；
结果以包含来源的处理回执返回；索引切换时把旧路由与冲突证据归档为 JSON，
可回看原索引依据、运行编号与权限。

### 运行

```bash
go test ./...
go run ./cmd/knowledgegate            # 默认 :8080，归档目录 data/archives
PORT=18080 ARCHIVE_DIR=/tmp/archives go run ./cmd/knowledgegate
```

### 接口

- `POST /query`：JSON 入参 `{"question":"...","version":"可选"}`，返回处理回执。
- `GET /receipt?question=...&version=...`：HTML 处理回执页，展示路由、冲突来源、
  并行召回原始结果与置信度对照。
- `GET /indexes`：查看全部索引及在线状态。
- `POST /indexes/{id}/switch`：入参 `{"status":"online|offline","operator":"..."}`，
  切换状态并把旧路由与冲突证据写入归档 JSON。
- `GET /archives` 与 `GET /archives/{name}`：列出与读回归档，核对运行编号与权限。

### 关键规则

- 主题/版本路由：关键词命中主题，问题中的 `v2.1` 或入参 `version` 指定版本；
  未指定版本且同主题有两个在线索引时判定为双索引冲突，高版本为主选，
  另一路作为 `rival` 冲突来源完整保留。
- 下线排除：`offline` 索引不参与选择，其 ID 记录在 `excludedIDs`。
- 模糊并行：命中多个主题或零命中时标记 `fuzzy`，对全部主题并行召回。
- 置信度对照：低于阈值 `0.35` 的候选淘汰；跨索引重复出现的文档获得互证加权；
  排序使用来源均值 + 互证加分，单路最高分不是唯一标准，单源候选仍保留待人工复核。
- 切换归档：归档文件含 `oldRoutes`、`conflictEvidence`（双方 runID、permission、
  basis）、操作人与时间戳，切换后可通过读回接口核对原索引依据。

### 目录结构

- `internal/catalog`：索引目录、状态管理与选择/冲突/下线规则。
- `internal/router`：主题与版本解析、模糊判定、路由记录。
- `internal/recall`：本地 mock 并行召回与置信度对照。
- `internal/archive`：切换归档 JSON 的写入、列举与读回。
- `internal/service`：查询编排与切换事务。
- `internal/httpapi`：JSON 接口与 HTML 回执页。
- `internal/seed`：本地 mock 索引、关键词与文档。
