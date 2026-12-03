# 多智能体路由与执行者切换服务

当多个智能体（执行者）能力重叠时，路由层依据 **任务类型、权限、成本、健康度** 四维评分选择执行者；切换时传递**结构化上下文与未完成动作**，通过副作用租约保证**两个代理不会同时负责同一副作用**；每次切换生成**带回执的记录**，切换页提交后落到该记录页；切换原因与未完成动作以 **JSON 文件**持久化。服务仅使用 **Go 1.24 标准库**（`net/http`、`encoding/json`、`html/template`、`embed`、`crypto/sha256` 等），无第三方依赖。执行者能力样本来自仓库内**本地 mock**（`mock/capabilities.json`，通过 `go:embed` 编入）。

## 快速开始

```bash
go run ./cmd/server                 # 默认监听 :8080，数据写入 ./data/switch_records.json
# 或自定义：
go run ./cmd/server -addr 127.0.0.1:18080 -data ./data -mock mock/capabilities.json -lease-ttl 30m
```

打开控制台：<http://localhost:8080/>。页面包含：本地 mock 能力样本、路由试算（评分明细）、切换表单（含「载入示例」）、切换记录列表；提交切换后浏览器跳转到 `/switches/{记录ID}` 回执记录页（无 JS 时表单 `POST /switches` 以 303 跳转同一页面）。

验证：

```bash
go test ./...                       # 路由/租约/存储/切换/HTTP 全量单元与端到端测试
./scripts/smoke.sh                  # 真实进程冒烟（构建+curl 全流程，需 curl、python3）
go vet ./... && gofmt -l .
```

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `mock/capabilities.json`、`mock/mock.go` | 本地 mock 能力样本（4 个能力重叠的执行者、5 类任务、权限/健康/样本指标）与加载器 |
| `internal/model` | 任务、执行者、能力样本、交接上下文、未完成动作、切换原因、回执、切换记录、评分类型与回执校验 |
| `internal/router` | 路由层：硬门槛（能力样本/权限/健康阈值/预算）+ 四维加权评分 + 确定性排序 |
| `internal/lease` | 副作用租约：互斥 Claim/原子 Transfer、单调栅栏令牌、TTL、冲突错误 |
| `internal/store` | `switch_records.json` 存储：读写锁 + 临时文件原子重命名 + 启动回读 |
| `internal/handoff` | 切换编排：校验、自动/显式选目标、上下文与动作交接、租约转移与失败回滚、回执签发、落盘 |
| `internal/server` | `net/http` 路由、中间件（日志/恢复）、JSON API 与表单跳转、记录页渲染 |
| `web/index.html` | 控制台单页（原生 JS/CSS，无外部资源） |
| `web/record.html` | 带回执的切换记录页模板（服务端渲染） |
| `cmd/server/main.go` | 入口：标志/环境变量、依赖装配、优雅关闭 |

## 路由评分规则

默认权重：能力 `0.40`（该任务类型样本成功率）、权限 `0.25`（必需权限覆盖）、成本 `0.15`（候选最低单次成本 / 该执行者成本）、健康 `0.20`（`health_score`），加权后归一到 0–100 分，同分按执行者 ID 升序保证确定性。

硬门槛（不满足即标记排除原因，不参与排名）：

- 必须存在该任务类型的本地 mock 能力样本；
- 必须具备任务类型目录（或请求）要求的全部权限；
- 健康分 ≥ `0.40` 且状态非 `unhealthy`（`agent-delta` 健康 0.32 会被排除，正是切换演示的来源）；
- 任务设置 `max_cost` 时，样本单次成本不得超预算。

切换时若未指定目标，路由会排除现任执行者后自动选择接替者；显式指定目标时，目标同样必须通过上述门槛。

## HTTP API

| 方法与路径 | 说明 |
| --- | --- |
| `GET /` | 控制台页面 |
| `GET /switches/{id}` | 切换落地的回执记录页（HTML） |
| `POST /switches` | 表单提交（字段 `request_json` 为切换请求 JSON），成功 303 到 `/switches/{id}` |
| `GET /healthz` | 健康检查与记录数 |
| `GET /mock/capabilities.json` | 原始本地 mock 样本 |
| `GET /api/agents` | mock 快照：任务类型目录 + 执行者能力样本 |
| `POST /api/route` | 路由试算，请求体为 `Task`，返回 `RoutingDecision`（含全部候选评分与排除原因） |
| `POST /api/switches` | 执行切换，返回 `201 {record, routing}`；冲突 `409`、无合格执行者 `422`、请求非法 `400` |
| `GET /api/switches` | 全部切换记录（按时间倒序） |
| `GET /api/switches/{id}` | 单条切换记录 JSON |
| `GET /api/switches/{id}/verify` | 重算 SHA-256 校验回执 |
| `GET /api/leases` | 当前全部副作用租约 |
| `POST /api/leases/claim` | 申请副作用租约 `{side_effect_key, agent_id, ttl_seconds}` |
| `POST /api/leases/release` | 释放租约 `{side_effect_key, agent_id}` |

切换请求示例：

```bash
curl -s -X POST http://localhost:8080/api/switches \
  -H 'Content-Type: application/json' -d @- <<'JSON'
{
  "task": {"id": "TASK-001", "type": "invoice_processing"},
  "from_agent_id": "agent-delta",
  "to_agent_id": "",
  "switch_reason": {"code": "health_degraded", "detail": "健康度下降、延迟升高"},
  "handoff_context": {"task_id": "TASK-001", "task_type": "invoice_processing",
    "phase": "invoice_validation", "checkpoint": {"validated": 3, "total": 5}},
  "unfinished_actions": [
    {"id": "ACT-1", "title": "开具发票 INV-001", "kind": "side_effect",
     "side_effect_key": "billing:invoice:INV-001", "status": "in_progress", "progress": 0.6}
  ]
}
JSON
```

## 持久化与回执

- JSON 文件默认 `data/switch_records.json`（可用 `-data` / `DATA_DIR` 改目录），内容是 `SwitchRecord` 数组；每条记录完整保存 `switch_reason`（原因代码 + 明细）、`handoff_context`（结构化上下文与检查点）、`unfinished_actions`（含状态、进度、副作用键、转交后负责人）、`side_effects`（租约与栅栏令牌）、`routing`（评分留痕）与 `receipt`。
- 写入采用「临时文件 + `fsync` + 原子 rename」，并由读写锁保护；进程重启后自动回读。
- 回执含 `receipt_id`、`record_id`、`algorithm=sha256` 与 `checksum`；校验和是对「除回执外的记录内容」做规范化 JSON 的 SHA-256，记录页与 `/api/switches/{id}/verify` 均可复验。

## 副作用互斥模型

每个会产生外部副作用的未完成动作携带稳定的 `side_effect_key`（如 `billing:invoice:INV-001`）。切换在同一把锁内对每个键执行原子 `Transfer(from, to)`：

- 键已有活跃租约且归属第三方 → 返回 `409` 冲突，本次切换不落记录，并回滚已转移的键；
- 交接成功后 `fencing_token` 单调递增，新持有者凭令牌负责，旧代理的迟到写操作可被下游凭令牌拒绝；
- 租约带 TTL（默认 30 分钟，`-lease-ttl` 可调），过期后可重新申请；`internal/lease` 测试覆盖 64 并发 Claim 仅 1 个赢家。

## 本地 mock 样本

`mock/capabilities.json` 是唯一能力数据源：`agent-alpha`（通用、权限全）、`agent-beta`（低成本高性价比，无生产/审查权限）、`agent-gamma`（审查/发布专家、高成本高健康）、`agent-delta`（老旧、健康 0.32，作为切换来源）。发票、数据抽取、客服等任务存在多代理能力重叠，可直接在控制台体验路由与切换。可用 `-mock /path/to.json` 或 `MOCK_CAPABILITIES_PATH` 替换样本文件。

## 设计说明

- 纯标准库实现，`go.mod` 声明 `go 1.24`，无 `go.sum`、无外部依赖；
- 页面资源通过 `embed` 编入二进制，单文件即可部署；
- 服务带请求日志、panic 恢复、请求体上限、读写超时与信号驱动的优雅关闭。
