# AI 附件引用撤销：三层引用查找 · Go 1.24 标准库服务 · 证据链与 JSON 同步

AI 附件被撤销时，必须沿**回答、会话、任务**三个层查找该附件的全部引用；
撤销服务由 **Go 1.24 标准库**实现的 HTTP 服务接管（`net/http` 方法路由、
`html/template` + `embed` 引用页、`encoding/json`、`crypto/sha256`、`sync`、
`context`、`testing`），**零第三方依赖**。撤销后立即阻止新访问，但保留
`AUD-*` 最小审计标识；仍被运行中任务引用的附件做**延迟清理**（任务结束后
才删除 mock 内容）；恢复某条引用必须**重新授权**，恢复理由由**本地 mock
授权中心**模拟生成并记录；引用页在撤销/清理后始终可读。全过程保留
sha256 哈希证据链，最小审计标识与延迟清理队列原子同步到 `data/audit.json`，
证据链落盘 `data/evidence-chain.json` 并与审计文件锚点互锁。

## 需求与实现对照

- **沿回答、会话、任务查找所有引用**：`internal/revoke/world.go` 的
  `Service.FindReferences` 先遍历全部**回答**（跨所有会话，含所属会话），
  再扫**会话**自身挂载的附件，最后扫**任务**输入引用；边索引
  `layer|sourceID|attachmentID` 解析到带生命周期状态的 `Reference`。
  演示世界固定 5 条引用：回答 2（`REF-0057-A1/A2`，分属两个会话）、
  会话 1（`REF-0057-SES`）、任务 2（运行中 `REF-0057-TASK-RUN`、
  已完成 `REF-0057-TASK-DONE`），测试断言三层数量与定位。
- **Go 1.24 标准库服务接管撤销**：`go.mod` 声明 `go 1.24`、无 `require`；
  `internal/web/server.go` 用 Go 1.22+ 方法模式路由注册 JSON API 与
  服务端渲染引用页，`cmd/revokedemo` 启动 HTTP 服务并在自动模式下经真实
  HTTP API 驱动完整脚本（与页面表单同一路径）。
- **恢复授权理由本地 mock 生成**：`internal/revoke/mockreason.go` 的
  `MockReasonAuthority` 纯本地、无网络，按引用层选择模板，结合附件名、
  来源、审计标识与操作员提示生成中文理由，并签发 `MOCK-AUTHZ-*`
  授权凭证（30m 有效期）；`ReauthorizeReference` 把理由与授权号写入
  `ReauthorizationRecord`、`audit.json` 与证据链。
- **撤销后阻止新访问，保留最小审计标识**：撤销把附件置 `revoked`、
  全部引用置 `revoked`；`ReadAttachment` 对无恢复授权的读取返回
  `*AccessDeniedError`（API 映射 `403`，清理后 `410`），错误体携带
  `AUD-*` 审计标识；`AuditMarker` 只含 `audit_id/attachment_id/
  revocation_id/at`，不含任何附件正文（测试断言两个 JSON 均不含
  附件机密标记串）。
- **运行任务附件延迟清理**：撤销时仅统计任务层且状态为 `running` 的
  任务，生成 `PendingCleanup`（`PCL-*`，`waiting_tasks`）；mock 块文件
  `data/blobs/<ATT>.blob` 保留。`FinishTask` 在任务结束时把任务移出等待
  集合，全部运行任务结束才 `BlobStore.Delete` 并把条目置 `cleaned`；
  多个运行任务时等待集合逐一收敛（`TestDelayedCleanupWaitsForAllRunningTasks`）；
  无运行任务时撤销即清理。
- **恢复引用需重新授权并记录原因**：恢复粒度为单条 `Reference`；
  仅 `revoked` 引用可恢复（活跃/已恢复返回 `409`），恢复后只有携带
  `?ref=<REF>` 的读取放行（证据 `access.allowed`），其他已撤销引用
  仍 `403`，证明授权不扩散。
- **引用页可读取**：`GET /references/{attachmentID}` 与 `/` 只渲染元数据、
  引用状态、审计标识、清理队列、恢复理由时间线与证据链，撤销后、清理后
  均返回 `200`（`TestReferencePageReadableBeforeAndAfterRevocation`）；
  页面表单走 PRG（303），禁用 JavaScript 也能完成全部操作。
- **完整撤权证据链 + JSON 同步**：`chain.go` 的事件用
  `seq/id/at/type/actor/details/prev_hash` 规范化计算 sha256，
  `VerifyChain` 重算链接与哈希，篡改即报错；12 个事件覆盖
  `world.seeded → revocation.requested → references.discovered →
  attachment.revoked → cleanup.deferred → access.denied →
  reference.reauthorized → access.allowed → … → task.finished →
  cleanup.completed → access.denied`。每个链事件都把链头
  `{count, head_hash}` 锚点同步进 `audit.json.evidence`，两文件链头一致；
  JSON 写入采用临时文件 + fsync + 原子 rename，重启自动重载并校验。

## 目录结构

```text
go.mod                          module attachrevoke，go 1.24，零第三方依赖
cmd/revokedemo/main.go          端到端演示入口（播种 + 脚本闭环 + 引用页服务）
internal/revoke/
  types.go          实体/状态/哨兵错误/AccessDeniedError/输入输出类型
  clock.go          时钟抽象（SystemClock 与可推进 FixedClock）
  keys.go           crypto/rand 前缀 ID、sha256、集合排序去重
  chain.go          哈希证据链事件、ComputeHash、VerifyChain
  evidence.go       evidence-chain.json 原子持久化与链校验
  audit.go          audit.json：AuditMarker/撤权/恢复授权/PendingCleanup 文档存储
  blob.go           本地 mock 附件块后端 data/blobs（Put/Get/Delete/Exists）
  mockreason.go     本地 mock 授权中心：上下文相关恢复理由 + MOCK-AUTHZ 凭证
  world.go          演示世界播种（5 引用/3 层）与 FindReferences 三层扫描、视图
  service.go       Service 组合根、快照查询、appendChainEvent 锚点同步
  revoke.go         RevokeAttachment：查找→撤权→标记→延迟清理入队→JSON 同步
  access.go         ReadAttachment 访问控制 + ReauthorizeReference mock 重新授权
  finish.go         FinishTask：任务结束推进延迟清理队列
  scenario.go       脚本场景前半（1-5 步）与回调装配
  scenario_flow.go  脚本场景后半（6-9 步：引用页/恢复/清理/链校验）
  service_test.go       图谱、撤销阻断、最小标识、mock 恢复与粒度测试
  lifecycle_test.go     延迟清理/多任务等待/立即清理/防篡改/重载/保密/端到端
internal/web/
  server.go             路由、页面数据组装、JSON 输出、错误→状态码映射、访问日志
  api.go                JSON API 处理器与证据校验
  forms.go              无 JS 表单 PRG 处理器
  templates/index.html  内嵌引用页（图谱/表单/队列/理由时间线/证据链 + 轻量轮询）
  server_test.go        页面可读性与 JSON API 全流程测试
  forms_test.go         表单 303 与 404/409/400 错误映射测试
```

## 运行演示

```bash
go run ./cmd/revokedemo                              # 默认 :18057，数据目录 ./data
go run ./cmd/revokedemo -addr :8080 -data ./data     # 自定义端口与数据目录
go run ./cmd/revokedemo -auto=false                 # 人工模式：只播种与查找，页面上手动操作
go run ./cmd/revokedemo -addr ""                    # 只跑闭环流程，不启动 HTTP 服务
```

演示固定附件 `ATT-0057-SPEC`《AI产品需求规格-v3.pdf》，脚本 9 步：

1. 播种 2 会话 / 2 回答 / 2 任务与 5 条三层引用，撤销前基线读取成功；
2. `FindReferences` 沿回答（2）、会话（1）、任务（2）找齐全部引用；
3. 经真实 `POST /api/attachments/{id}/revoke` 撤销，生成 `REV-*` 与最小
   审计标识 `AUD-*`，5 条引用全部 `revoked`；
4. 撤销后无恢复引用读取被 `403` 拒绝，错误体携带同一 `AUD-*`；
5. 运行中任务 `TASK-0057-RUN` 触发 `PCL-*` 延迟清理（pending，等待该任务），
   mock 块文件保留；已完成任务 `TASK-0057-DONE` 不阻塞；
6. `GET /references/ATT-0057-SPEC` 返回 200，5 条 revoked 引用与证据链完整可见；
7. 对回答引用 `REF-0057-A1` 调重新授权 API，本地 mock 生成理由与
   `MOCK-AUTHZ-*`；持 `?ref=REF-0057-A1` 读取成功，另一引用仍 `403`；
8. `POST /api/tasks/TASK-0057-RUN/finish` 推进队列：块文件删除、
   清理条目 `cleaned`、附件 `cleaned`；
9. 清理后即使持恢复引用也返回 `410`；`VerifyChain` 通过（12 事件），
   `audit.json.evidence.head_hash` 与链尾哈希一致。

跑完后服务保持运行，打开 `http://localhost:18057/references/ATT-0057-SPEC`
即可操作页面；`-auto=false` 时可在页面依次点击“执行撤销”“重新授权”
“结束任务并推进延迟清理”，观察状态与 JSON 实时变化。

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/` | 引用页（默认演示附件，`?attachment=ID` 切换） |
| `GET` | `/references/{id}` | 指定附件的引用页：图谱、表单、清理队列、理由时间线、证据链 |
| `GET` | `/healthz` | 健康检查 `ok` |
| `GET` | `/api/attachments` | 附件列表 |
| `GET` | `/api/attachments/{id}` | 附件 + 三层引用视图 + 最近审计标识 |
| `GET` | `/api/attachments/{id}/content?ref=REF-*` | 附件内容读取；撤销 `403`、清理 `410`，错误体含 `audit_id` |
| `POST` | `/api/attachments/{id}/revoke` | 撤销全部引用，body `{"operator":"...","reason":"..."}` |
| `GET` | `/api/references?attachment_id=ID` | 引用列表/视图 |
| `POST` | `/api/references/{id}/reauthorize` | 重新授权，body `{"requested_by":"...","hint":"..."}`；理由由 mock 生成 |
| `POST` | `/api/tasks/{id}/finish` | 结束运行任务并推进延迟清理 |
| `GET` | `/api/audit` | `audit.json` 完整文档（最小标识/撤权/恢复/清理队列） |
| `GET` | `/api/pending-cleanups` | 延迟清理队列快照 |
| `GET` | `/api/evidence` | 哈希证据链事件 |
| `GET` | `/api/evidence/verify` | 链校验，返回 `{ok, events, head_hash}` |
| `POST` | `/attachments/{id}/revoke` | 页面表单撤销，303 → `/references/{id}?done=revoked` |
| `POST` | `/references/{id}/reauthorize` | 页面表单恢复，303 → `?done=reauth&ref=...` |
| `POST` | `/tasks/{id}/finish` | 页面表单结束任务，303 → `?done=cleaned` |

错误映射：未知实体 `404`（`ErrNotFound`）；重复撤销/对非 revoked 引用恢复
`409`（`ErrAlreadyRevoked`/`ErrNotRevoked`）；参数缺失或结束非运行任务
`400`（`ErrInvalidInput`）；撤销后访问 `403`（`ErrAccessRevoked` +
`AccessDeniedError.AuditID`）；清理后访问 `410`（`ErrAttachmentCleaned`）。

```bash
curl -s localhost:18057/api/audit | jq '.audit_markers, .pending_cleanups'
curl -s -X POST localhost:18057/api/attachments/ATT-0057-SPEC/revoke \
  -H 'Content-Type: application/json' \
  -d '{"operator":"周岚","reason":"合规下架：撤回全部引用"}'
curl -s 'localhost:18057/api/attachments/ATT-0057-SPEC/content' | jq
curl -s -X POST localhost:18057/api/references/REF-0057-A1/reauthorize \
  -H 'Content-Type: application/json' -d '{"requested_by":"陈默","hint":"验收对照"}' | jq .reason
curl -s localhost:18057/api/evidence/verify | jq
```

## JSON 文件

默认目录 `data/`（`-data` 可改；`/data/` 已在 `.gitignore`）：

- `data/audit.json`：`audit_markers`（最小审计标识）、`revocations`
  （含每条引用的层/来源/状态摘要）、`reauthorizations`（mock 理由全文、
  `mock_authz_id`、模板、有效期）、`pending_cleanups`（等待任务集合、
  `pending/cleaned`、`blob_deleted`、时间戳）、`evidence`（链文件、事件数、
  链头哈希锚点）。
- `data/evidence-chain.json`：`events[]`，每事件含 `seq/id/at/type/actor/
  details/prev_hash/hash`，哈希输入为固定字段顺序的规范化 JSON。
- `data/blobs/<ATT-ID>.blob`：本地 mock 附件内容；延迟清理执行时删除。

## 测试

```bash
go test ./...
go test -race ./...
go vet ./...
gofmt -l .
```

覆盖：三层引用查找数量与跨会话定位、撤销扇出与状态写回、撤销后 `403` 且
审计标识一致、重复撤销/空原因/未知实体错误映射、mock 理由上下文与授权号、
单引用恢复的粒度放行（恢复引用可读、其他引用仍拒、重复恢复 409）、
单任务延迟清理等待与完成后 `410`、多运行任务集合逐一收敛、无运行任务立即
清理、证据链事件完整性与篡改检测、JSON 跨重启重载与链校验、JSON 不含附件
正文、端到端场景全断言；Web 层覆盖引用页撤销前后 `200` 与关键内容、
JSON API 全流程（撤销→403→恢复→200→他引 403→任务清理→410→链校验）、
表单 303 PRG 与 `404/409/400` 映射。
```
