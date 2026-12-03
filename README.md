# 智能体提权申请与任务级权限回收（Go 1.24 标准库）

智能体执行任务时发现权限不足，可生成提权申请，明确**目标动作、必要范围、最短期限**；
审批通过后权限由本地 mock 权限中心下发且**只对当前任务生效**，任务结束自动回收；
同一需求的重复申请**合并为一单但保留每条新理由**；审批页可查看申请、理由时间线与审批操作；
**权限回收结果与重复理由记入 JSON 文件**。全部能力仅使用 Go 1.24 标准库
（`net/http`、`html/template`、`encoding/json`、`time`、`crypto/rand`、
`crypto/sha256`、`sync`、`context`、`testing`），无第三方依赖。

## 需求与实现对照

- **权限不足生成提权申请**：`internal/escalation/agent.go` 的 `Agent.EnsurePermission`
  先做任务级 `Check`，被拒后调用 `Service.Submit`。申请三要素为 `Action`（目标动作）、
  `Scope`（必要范围：资源类型 / 资源 URI 集合 / 操作集合）、`MinDurationText`
  （最短期限，用标准库 `time.ParseDuration` 解析，并校验为正数且不超过 24h）。
- **目标、范围、最短期限用 Go 1.24 标准库完成**：`go.mod` 声明 `go 1.24`；期限解析与
  TTL 计算用 `time`，ID 与去重键用 `crypto/rand` + `crypto/sha256`，JSON 落盘用
  `encoding/json` + 临时文件原子 rename，审批页用 `net/http`（Go 1.22+ 方法路由）
  + `html/template` + `embed`。
- **必要权限由本地 mock 供给**：`internal/escalation/mockperm.go` 的 `MockAuthority`
  内置权限目录 `Catalog`、mock 文件后端与密钥库；审批通过后 `GrantFromRequest` 下发
  任务级授权（TTL 取申请的最短期限），`Check` 按 `任务ID + 动作 + 资源 + 操作 + 有效期`
  精确匹配。
- **审批通过后权限只对当前任务生效**：每条 `Grant` 绑定 `TaskID`，其他任务上下文一律拒绝
  （演示第 6 步与 `TestApproveIssuesTaskScopedGrant` 覆盖跨任务、跨操作、跨动作、跨资源）。
- **任务结束自动回收**：`Service.EndTask` 调用 `MockAuthority.RevokeTask` 回收该任务全部
  授权，生成 `RevocationRecord`（每条授权的 `revoked/expired/revoke_failed` 明细与计数）
  并写入 JSON；`ReapExpired` + `StartReaper` 另按最短期限 TTL 做兜底回收。
- **重复申请合并但保留新理由**：去重键为 `sha256(taskID|action|规范化 scope)`；命中
  pending/approved 同键申请时不新建单，追加 `ReasonEntry`、`MergeCount++`，并把新理由
  作为 `DuplicateReasonRecord` 追加到 JSON；审批页理由时间线完整展示每条新理由。
- **审批页可查看**：`internal/web/templates/index.html` 服务端渲染申请卡片、理由时间线、
  批准/拒绝表单（PRG 重定向，禁用 JavaScript 也可审批），底部展示重复理由表与回收结果表；
  页面每 4 秒轮询 `/api/requests`，状态变化自动刷新。
- **JSON 记录回收结果与重复理由**：`AuditStore` 将 `duplicate_reasons` 与 `revocations`
  写入 `data/audit.json`，临时文件 + fsync + rename 原子落盘，进程重启自动加载已有记录。

## 目录结构

```text
go.mod                          module escalation，go 1.24，零第三方依赖
cmd/escalationdemo/main.go      端到端演示入口（启动审批页并跑完整闭环）
internal/escalation/
  types.go        申请 / 范围 / 理由 / 审批 / 授权 / 回收记录类型与错误
  clock.go        时钟抽象（SystemClock 与可推进的 FixedClock）
  keys.go         随机 ID、范围规范化与重复申请去重键
  audit.go        audit.json 读写（原子写入、重载、深拷贝快照）
  mockperm.go     本地 mock 权限中心：目录、Check、Grant、Revoke、TTL、mock 受控资源
  service.go      提交校验、重复合并、批准/拒绝、任务结束回收、TTL 兜底回收
  agent.go        智能体：权限检查、提交申请并等待审批、执行受控动作、重复上报
  scenario.go     脚本化端到端场景（8 个步骤，含两次重复申请）
  service_test.go / lifecycle_test.go   领域层测试
internal/web/
  server.go             HTTP 路由、JSON API、表单 PRG、访问日志
  templates/index.html  审批页（内嵌样式与轻量轮询脚本）
  server_test.go        页面渲染 / API / 表单 / 审计接口测试
```

## 运行演示

```bash
go run ./cmd/escalationdemo                              # 默认 :8080，自动经审批 API 批准
go run ./cmd/escalationdemo -addr :18054 -data ./data    # 自定义端口与审计目录
go run ./cmd/escalationdemo -auto-approve=false          # 人工模式：在审批页点批准，智能体继续
go run ./cmd/escalationdemo -addr ""                     # 只跑闭环流程，不启动 HTTP 服务
```

演示任务为 `TASK-20261204-UID4-0054`、智能体 `brief-agent`，脚本分 8 步：

1. 尝试 `protected.read` 读取简报模板与 mock 密钥库凭证，mock 判定无任务授权并拒绝；
2. 生成提权申请 `REQ-*`：目标动作 `protected.read`，必要范围为
   `mock-fs://protected/daily-brief-template.md` 与
   `mock-vault://secrets/daily-brief-token`（操作仅 `read`），最短期限 `10m`，附首条理由；
3. 等待期间两次重复检测提交新理由，均合并到同一申请（合并次数 1、2），新理由全部保留并写入 JSON；
4. 自动模式通过 `POST /api/requests/{id}/approve` 批准（与页面按钮同一路径）；
   人工模式由审批页表单批准；
5. 本地 mock 下发任务级授权 `GRANT-*`（TTL 10m），智能体重试成功读取两份资源；
6. 用其他任务 `TASK-OTHER-UNRELATED` 访问同一资源被拒绝，证明权限不跨任务；
7. 任务结束 `EndTask` 自动回收授权，生成回收结果 `REV-*`（`revoked` / `success`）并写入 JSON；
8. 回收后本任务复检同样被拒绝。

演示跑完后 HTTP 服务保持运行，打开 `http://localhost:8080/` 即可查看已批准申请、
3 条理由时间线、2 条重复理由表与 1 条回收结果表；`-auto-approve=false` 时申请会停在
待审批状态，在页面填写审批人/意见后点击“批准”，演示随即继续并完成自动回收。

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/` | 审批页：申请卡片、理由时间线、批准/拒绝表单、审计记录表 |
| `GET` | `/healthz` | 健康检查 |
| `GET` | `/api/requests` | 全部提权申请快照（JSON） |
| `GET` | `/api/audit` | `audit.json` 内容（重复理由 + 回收结果） |
| `POST` | `/api/requests/{id}/approve` | JSON 批准，body 可选 `{"decided_by":"...","note":"..."}` |
| `POST` | `/api/requests/{id}/reject` | JSON 拒绝 |
| `POST` | `/requests/{id}/approve` | 页面表单批准，303 重定向 `/?done=approve` |
| `POST` | `/requests/{id}/reject` | 页面表单拒绝，303 重定向 `/?done=reject` |

```bash
curl -s localhost:8080/api/requests | python3 -m json.tool
curl -s -X POST localhost:8080/api/requests/REQ-xxxx/approve \
  -H 'Content-Type: application/json' \
  -d '{"decided_by":"审批员","note":"同意最小范围"}'
curl -s localhost:8080/api/audit | python3 -m json.tool
```

错误映射：未知申请 `404`（`ErrNotFound`）、非待审批状态重复决策 `409`（`ErrNotPending`）、
参数/期限非法 `400`（`ErrInvalidRequest`）。

## JSON 审计文件

默认路径 `data/audit.json`（`-data` 可改目录；`/data/` 已加入 `.gitignore`）：

```json
{
  "version": 1,
  "updated_at": "2026-12-04T04:21:01+08:00",
  "duplicate_reasons": [
    {
      "id": "DUP-xxxxxxxx",
      "at": "2026-12-04T04:21:00.711+08:00",
      "request_id": "REQ-cfd30ab8",
      "task_id": "TASK-20261204-UID4-0054",
      "action_id": "protected.read",
      "scope": { "resource_type": "mock-fs", "resources": ["mock-fs://...", "mock-vault://..."], "operations": ["read"] },
      "merge_count": 1,
      "new_reason": "重复申请时补充的新理由（原样保留）",
      "source": "agent.recheck-scope"
    }
  ],
  "revocations": [
    {
      "id": "REV-34a4507a",
      "at": "2026-12-04T04:21:01.416+08:00",
      "task_id": "TASK-20261204-UID4-0054",
      "trigger": "task_end",
      "reason": "任务完成，按策略自动回收任务级提权",
      "result": "success",
      "revoked_count": 1,
      "expired_count": 0,
      "failed_count": 0,
      "grants": [
        { "grant_id": "GRANT-b9c729c1", "action_id": "protected.read", "status": "revoked", "detail": "任务完成，按策略自动回收任务级提权" }
      ]
    }
  ]
}
```

`trigger` 取值 `task_end`（任务结束自动回收）或 `ttl_expiry`（到达申请最短期限的兜底回收）；
单条授权 `status` 取值 `revoked` / `expired` / `revoke_failed`。

## 测试

```bash
go test ./...
go test -race ./...
go vet ./...
```

覆盖：申请三要素校验（缺字段、非法 duration、非正、超过 24h 上限）、重复合并与新理由
JSON 留痕、去重键按任务/动作/规范化范围生效（资源乱序仍合并、跨任务或扩大范围不合并）、
批准后任务级授权精确匹配（跨任务/跨操作/跨动作/跨资源均拒绝）、授权 TTL 等于最短期限、
拒绝信号唤醒智能体并返回错误、任务结束回收与回收后复检、TTL 兜底回收、审计文件跨重启重载、
端到端场景断言（两次合并、三条理由、跨任务隔离、回收计数与 JSON 记录）、审批页关键内容渲染、
JSON API 批准、表单 303 重定向、合并理由在页面与 `/api/audit` 可见、`404/409` 错误映射。
