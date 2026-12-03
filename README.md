# 20261204

Repository initialized for 20261204.

## 文档稳定归组与关键证据服务

多个知识索引返回的同一文档可能存在复制件、翻译件和不同版本。本服务先把
检索命中归并到稳定文档组，再为每个组选择关键证据，并通过 HTTP 接口输出
结果页所需的数据。归组实现只依赖 Go 1.24 标准库，关键证据来自本地 mock。

### 设计要点

- 三类归并关系（`internal/docgroup/group.go`，并查集 + 确定性组 ID）：
  - 复制件：`contentHash` 相同的命中归为一组，合并后仍保留全部索引来源。
  - 翻译件：`translationGroupId` 相同但语言不同的命中归为一组。
  - 版本：`lineageId` 相同的不同版本归为一组；去重不掩盖版本差异，
    `versions` 按版本号新到旧列出，`hasVersionDiff` 标记跨版本组。
- 稳定文档组：组 ID 由全部成员键排序后做 SHA-256 派生，输入顺序变化不
  改变归组结果，跨运行保持稳定。
- 关键证据（`internal/docgroup/evidence.go`）：从本地 mock JSON 读取，
  成员级记录优先、lineage 级记录其次、最后兜底；同分时按分数和文档 ID
  确定性选择。
- 错误合并可拆分、可恢复（`internal/docgroup/service.go`）：
  - `POST /api/v1/groups/{id}/split` 按成员键分区拆分，记录原组 ID、
    分区与结果组 ID；拆分后子组仍各自展示索引来源、版本差异和证据。
  - `POST /api/v1/splits/{id}/restore` 恢复原来源，历史记录保留
    `restoredAt` 时间戳。
- JSON 持久化（`internal/docgroup/store.go`，原子写）：
  - `index_sources.json`：每个命中的索引来源，合并后仍可查询。
  - `split_relations.json`：拆分关系与恢复状态。
- 结果页由接口完成：服务只返回 JSON，不渲染页面。

### 目录结构

- `cmd/docgroupd`：HTTP 服务入口。
- `internal/docgroup`：领域类型、归组、mock 证据、JSON 存储与服务编排。
- `internal/httpapi`：`net/http` 路由与 JSON 处理。
- `data/mock`：本地 mock 检索命中（`documents.json`）和证据（`evidence.json`）。

### 接口

- `GET  /api/v1/groups`：结果页数据（文档组、版本差异、索引来源、关键证据）。
- `GET  /api/v1/groups/{id}`：单个文档组。
- `POST /api/v1/groups/{id}/split`：拆分错误合并，请求体
  `{"partitions":[["成员键..."],["成员键..."]],"reason":"..."}`。
- `POST /api/v1/splits/{id}/restore`：恢复原来源（参数也支持组 ID）。
- `GET  /api/v1/splits`：拆分关系。
- `GET  /api/v1/sources`：全部索引来源（含被去重合并的来源）。
- `GET  /healthz`：健康检查。

### 运行与测试

```bash
go test ./...
go run ./cmd/docgroupd -addr :8080 \
  -docs data/mock/documents.json \
  -evidence data/mock/evidence.json \
  -data-dir data/runtime
```

服务启动后可访问 `http://127.0.0.1:8080/api/v1/groups`。索引来源与拆分
关系 JSON 写入 `-data-dir` 指定目录。
