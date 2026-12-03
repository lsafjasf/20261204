# 子问题依赖检索编排服务（Go 1.24，仅标准库）

把一个复杂问题拆成带依赖关系的子问题 DAG，由本地 mock 提供「拆题」和「召回候选」，
主服务负责依赖调度、证据合并、缺口阻断、分支重跑、分页回读、单节点撤销，并把每跳证据与
撤销记录归档为 JSON 文件。

## 需求映射

| 需求 | 实现位置 |
| --- | --- |
| 复杂问题先拆成有依赖的子问题，再逐步检索并合并证据 | `internal/engine`（拓扑调度 + 证据合并） |
| 子问题依赖通过 Go 1.24 标准库处理 | `slices.Sort/Contains`、Kahn 拓扑排序，无第三方依赖 |
| 拆题与召回候选从本地 mock 取得 | `internal/mock`，以 `httptest.Server` 暴露在 127.0.0.1 |
| 缺前置证据时停止下一跳并说明缺口 | 节点标记 `blocked`，写入 `gapReason` 并沿 DAG 传播根因，汇总到 `gaps` |
| 重复子问题不得重复调用 | 已完成节点跳过 + `fingerprint` 别名复用；重复执行/空编辑/重复撤销返回 409 |
| 用户可修改子问题并重跑受影响分支 | `PUT /runs/{id}/subs/{sub}` + `POST /runs/{id}/rerun` |
| 分支检索页可回读 | `GET .../hops` 与 `POST .../pages`（游标分页，每跳落盘） |
| 子问题结果可单独撤销 | `POST .../undo`，归档旧结果，下游转为 `stale` |
| 每跳证据与撤销记录归档到 JSON | `data/archive/<run>/run.json`、`hops.json`、`undos.json` |

## 目录结构

```
cmd/retrieval/        服务入口与请求日志
internal/model/       DAG 节点、跳、结果、撤销、运行状态类型
internal/mock/        本地拆题/召回 mock（进程内实现 + HTTP 服务/客户端）
internal/store/       JSON 文件归档（原子写）
internal/engine/      DAG 校验、拓扑调度、去重、缺口、重跑、分页、撤销
internal/httpapi/     JSON HTTP 边界
```

## 运行

```bash
go run ./cmd/retrieval -addr 127.0.0.1:8080 -data data/archive -gap-keywords 机密
```

- `-gap-keywords`：逗号分隔，命中的召回查询强制返回空候选，用于演示缺口阻断。
- 启动后 mock 与编排 API 都只监听 127.0.0.1。

## HTTP API

| 方法与路径 | 说明 |
| --- | --- |
| `POST /runs` | 拆题并创建 DAG（body: `id`,`question`） |
| `GET  /runs/{id}` | 回读完整运行状态 |
| `POST /runs/{id}/execute` | 按拓扑序执行整图，已完成节点不重复召回 |
| `GET  /runs/{id}/subs/{sub}/hops` | 回读该子问题已归档的所有检索页 |
| `POST /runs/{id}/subs/{sub}/pages` | 按游标取下一页（body: `cursor`，首页传空串） |
| `PUT  /runs/{id}/subs/{sub}` | 修改文本/依赖（body: `text`,`deps`），受影响分支转 `stale` |
| `POST /runs/{id}/rerun` | 仅重跑失效/撤销/阻断且可恢复的分支 |
| `POST /runs/{id}/subs/{sub}/undo` | 撤销单个结果（body: `reason`），旧结果写入 `undos.json` |

## 状态机

`pending → ready/running → done`；异常路径为 `blocked`（缺证据）、`stale`（上游变更）、
`canceled`（用户撤销）。`stale/canceled/blocked` 节点在前置齐备时可经 `rerun` 回到 `done`。

## 测试

```bash
go test ./...
```

覆盖：DAG 调度与合并、重复调用去重、缺口阻断与根因传播、分页回读、单节点撤销、
空编辑/环依赖拒绝、受影响分支重跑与恢复，以及走真实本地 mock HTTP 的端到端链路。
