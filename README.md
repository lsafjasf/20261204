# sessionmigrate · 会话状态升级与恢复控制台

把会话状态从 `session-state/1.0` 迁移到 `session-state/2.0`：迁移**消息、分支、摘要、待执行工具计划**四类核心数据，完整保留**分支图**（父边 + 合并边 + 分叉点），为旧客户端生成严格 v1 投影；未知字段与兼容性判定由**本地确定性 mock**（`local-mock-compat-judge`）完成，不调用真实模型、无网络。迁移前保存**旧结构快照**与**回退点**到 JSON 文件，失败自动回退，也可经恢复页/API 手动回退。恢复页通过 JSON 接口展示与操作。

实现仅使用 **Go 1.24 标准库**（`go.mod` 声明 `go 1.24`，无第三方依赖），并用 Go 1.24.4 构建与测试通过；Go 1.27 同样可 `go test ./...`。

## 快速开始

```bash
# 1) 运行三段演示场景，生成 data/ 与 artifacts/session-migration-report.json
go run ./cmd/sessionmigrate demo

# 2) 启动恢复控制台（默认 127.0.0.1:18097，与参考运行端口一致）
go run ./cmd/sessionmigrate serve
# 打开 http://127.0.0.1:18097/ 查看恢复页；接口见下文

# 3) 测试 / 静态检查
go test ./...
go vet ./...
gofmt -l .
```

评测/脚本常用的“构建后根标志直接启动”方式同样支持（无 Subcommand；空数据目录会自动跑演示场景）：

```bash
go build -o bin/sessionmigrate ./cmd/sessionmigrate
./bin/sessionmigrate -data /tmp/u0051-data -addr 127.0.0.1:<port>
# 兼容 -data-dir、--addr、-port、PORT、SESSION_MIGRATE_ADDR；SIGINT/SIGTERM 优雅退出
```

本机若默认 `go` 是 1.27，可显式使用 Go 1.24.4：
`PATH=/home/hj/go124/go/bin:$PATH GOTOOLCHAIN=local go test ./...`

其他子命令：

```bash
go run ./cmd/sessionmigrate seed                                      # 只写入三个 v1 夹具
go run ./cmd/sessionmigrate migrate --session sess-demo-branch        # 迁移单个会话
go run ./cmd/sessionmigrate rollback --migration <mig-id> --reason 说明
go run ./cmd/sessionmigrate report --out artifacts/session-migration-report.json
go run ./cmd/sessionmigrate serve --addr 127.0.0.1:18097 --data-dir data
```

`serve` 在 `data/sessions` 为空时会自动播种演示数据；也支持 `SESSION_MIGRATE_ADDR` 与 `PORT` 环境变量覆盖监听地址。

## 演示场景

`demo` 每次会把三个内置 v1 夹具重置到 `data/sessions/`，然后依次执行：

- `sess-demo-branch`：5 分支 / 18 消息 / 3 摘要 / 3 工具计划，含 1 条合并边与 3 个注入未知字段；迁移成功，分支图指纹前后一致，回退点保留（`retained`）。
- `sess-demo-manual`：2 分支 / 4 消息 / 1 摘要 / 1 待执行计划；迁移成功后走与恢复页/API 相同的回退路径做人工回退演练，会话文件字节级恢复到快照（回退点 `restored`）。
- `sess-demo-rollback`：含未知枚举 `messages[2].role="agent"`（C03 阻断）与来源不明的 `legacy_blob`（C05 剥离）；mock 判定阻断后自动回退（回退点 `rolled_back`），不写 v2 会话与旧投影。

单轮 `demo` 的汇总：3 会话 / 3 记录（成功 1、回退 2）/ 3 回退点 / 3 快照 / 30 条发现 / 1 阻断判定 / 2 张分支图保留、0 破损。

## 数据布局（全部为 JSON 文件）

```
data/
  sessions/<session-id>.json                 # 当前会话文档（迁移后为 2.0，回退后为 1.0 原字节）
  snapshots/<session-id>/<migration-id>.snapshot.json   # 迁移前旧结构原样字节 + SHA-256
  legacy/<session-id>.v1.json               # 严格 session-state/1.0 投影（DisallowUnknownFields 可解码）
  migrations/<migration-id>.json            # 完整迁移日志：阶段、发现、判定、图、计数、回退信息
  rollback-points.json                      # 回退点索引（retained / restored / rolled_back）
  report.json                               # 与 artifacts/session-migration-report.json 同构的报告
```

报告顶层结构与 `GET /api/recovery` 响应一致：`generated_at / toolchain / module / mock_model / legacy_clients / totals / state{sessions, records, rollback_points, snapshots}`。

## HTTP 恢复接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查 |
| GET | `/` | 恢复页（`internal/sessionmigrate/templates/index.html` 服务端渲染） |
| GET | `/api/recovery` | 完整恢复报告 JSON |
| GET | `/api/sessions` | 会话清单与四要素计数 |
| GET | `/api/sessions/{id}` | 当前会话文档 |
| GET | `/api/sessions/{id}/legacy` | 严格 v1 旧客户端投影（无则 404） |
| GET | `/api/migrations` / `/api/migrations/{id}` | 迁移日志列表 / 单条 |
| GET | `/api/snapshots` | 快照元数据 |
| POST | `/api/migrate` | body `{"session_id":"...","trigger":"..."}`，返回迁移记录（阻断时 HTTP 200 + `status=rolled_back`） |
| POST | `/api/rollback` | body `{"migration_id":"...","reason":"..."}`，按快照恢复 |

未知 `/api/*` 路由返回 404 JSON；页面按钮调用上述 POST 接口后自动刷新。

## 兼容性 mock 判定规则

| 用例 | 发现 | 判定 | 旧客户端可读 | 处理 |
| --- | --- | --- | --- | --- |
| C01 | 顶层 `client_experiments` 未知字段 | `drop` | 是 | 迁移时丢弃并留痕 |
| C02 | `messages[*].x_trace_id` 未知字段 | `drop` | 是 | 丢弃，不影响内容与分支归属 |
| C03 | `messages[*].role` 未知枚举（如 `agent`） | `block` | 否 | 中止迁移并自动回退 |
| C04 | `branches[*].graph_hint` 未知字段 | `preserve` | 是 | 保留到 v2 `legacy_extensions`，不动图拓扑 |
| C05 | 顶层 `legacy_blob` 未知大对象 | `drop` | 是 | 无法确认语义，剥离 |
| U01 | 升级结构 `session` 包装对象 | `map` | 是 | 展开回 v1 顶层 `session_id/title/时间` |
| DEFAULT | `position/scope/status/input/parent/merge/resume` 等 v2 结构差异 | `drop_legacy` | 是 | 保留在 v2，但不投影进严格 v1 视图 |

判定器是 `CompatJudge` 接口的确定性本地实现；替换为真实模型只需实现该接口，流水线与报告不变。

## 分支图指纹

边规范化为 `kind|child|parent|fork@<message>`（合并边为 `merge|<branch>|into|<target>`，根分支另加 `parent|<root-branch>|<root>|fork@-` 锚点边），按字符串排序后取 `SHA-256(join(lines,"\n")+"\n")`。迁移前后指纹必须一致；测试用两组已知哈希锁定该算法（含 5 分支 + 1 合并边的富图与 2 分支图）。

## 代码结构

- `cmd/sessionmigrate/main.go`：CLI 子命令与参数。
- `internal/sessionmigrate/`：`types.go` 报告/记录模型；`schema.go` v1/v2 结构、未知字段扫描、严格解码；`graph.go` 图与指纹；`compat.go` mock 判定；`transform.go` 迁移与 v1 投影；`store.go` JSON 原子存储；`migrate.go` 分阶段流水线与回退；`report.go` 聚合；`server.go` HTTP；`templates/index.html` 恢复页；`seeddata/*.json` 三个确定性夹具；`*_test.go` 覆盖图指纹、判定规则、端到端场景、回退循环与 HTTP。
