# 跨会话交接包服务（Go 1.24 标准库）

跨会话交接任务时，把**目标、上下文、记忆、检查点、权限快照**五要素打包成不可变交接包；
新会话（接收方）只能**恢复被允许的数据**——逐条策略裁决 + 接收方本地 mock 授权双重闸门；
模型与工具版本差异提示全部来自**本地 mock**，任何版本变化都强制接收方**重新确认**；
交接封存后**旧会话进入只读**，一切写入返回 409 并留审计；交接页与诊断数据结果导出到
`artifacts/handover-page.json` 与 `artifacts/handover-page.html`；目标、记忆、检查点等
全部以独立 JSON 文件留存。**仅依赖 Go 1.24 标准库，无第三方依赖、无网络调用。**

## 需求与实现对照

| 任务要求 | 实现位置与行为 |
| --- | --- |
| 打包目标、上下文、记忆、检查点、权限快照 | `internal/domain/package.go` 的 `HandoverBundle` 五字段；`internal/handover/package.go` 的 `CreatePackage` 从 `goals/contexts/memories/checkpoints/permissions` 五个 JSON 集合组装，并计算内容哈希 |
| 新会话只能恢复被允许的数据 | `internal/handover/policy.go` 逐条裁决（`allow` / `scope` / `deny` + 凭据隔离）；`confirm.go` 的 `RestorePackage` 用接收方 mock 授权**重算裁决**，只把允许条目复制到新会话，拒绝条目进入 `RestoreReport.DeniedItemIDs` |
| 放在 Go 1.24 标准库服务中 | `go.mod` 声明 `go 1.24`；只用 `net/http`（Go 1.22+ 方法路由）、`html/template`、`embed`、`encoding/json`、`crypto/rand`、`crypto/sha256`、`time`、`sync`；入口 `cmd/handover/main.go` |
| 模型与工具版本差异提示取自本地 mock | `internal/mockenv/catalog.go`（确定性版本目录与接收方授权）+ `diff.go`（semver 比较、changed/added/removed/unchanged、中文提示、指纹）；页面与 `/api/packages/{id}/version-diff` 均取自该 mock |
| 交接后旧会话进入只读状态 | `SealPackage` 把源会话置为 `read_only` 并记录 `ReadOnlyPackage`；`sessions.go` 五个写入方法与新建包路径统一过 `ensureWritableLocked`，违规返回 `ErrSessionReadOnly`（HTTP 409）并写 `readonly_blocked` 审计 |
| 任何模型或工具版本变化都需提示重新确认 | 差异报告中凡 `RequiresReconfirm=true`（变化/新增/移除）即 `Changed`；`ConfirmPackage` 在 `Changed && !acknowledgeVersionChanges` 时返回 409 `version_reconfirm_required` 并携带 diff；恢复时校验确认指纹，确认后版本再漂移返回 409 `version_drift` |
| 交接页放在保留诊断信息的数据结果 | 服务端渲染交接页 `internal/web/templates/handover.html`；每次封存/确认/恢复及启动时导出 `artifacts/handover-page.json`（页面视图模型 + `diagnostics`：Go 版本、集合计数、JSON 文件清单/字节/时间、审计数）与同源静态快照 `artifacts/handover-page.html`；`POST /api/diagnostics/export` 可重新导出 |
| 交接接收方需重新确认 | `ConfirmPackage` 要求 `acknowledge=true`，生成 `Confirmation`（接收方、时间、版本指纹、版本确认标志）写入 `confirmations.json`；未确认直接恢复返回 409 `confirmation_required` |
| 目标、记忆和检查点在 JSON 文件中留存 | `data/goals.json`、`data/memories.json`、`data/checkpoints.json`（另有 `contexts/permissions/packages/confirmations/restores/sessions/audit.json`），全部「临时文件 + fsync + rename」原子写 |

## 运行

```bash
# 推荐使用本机 Go 1.24.4 工具链（也可用系统 Go 1.27 直接构建）
GOTOOLCHAIN=local /home/hj/go124/go/bin/go run ./cmd/handover \
  -data ./data -artifacts ./artifacts -addr 127.0.0.1:18090
# 打开 http://127.0.0.1:18090/  （控制台列出演示交接包，点击进入交接页）
```

参数与环境变量：`-data`（默认 `./data`，或 `HANDOVER_DATA_DIR`）、
`-artifacts`（默认 `./artifacts`，或 `HANDOVER_ARTIFACT_DIR`）、
`-addr`（默认 `:8080`，或 `HANDOVER_ADDR`；端口被占用时自动回退随机端口并在日志打印）、
`-uid`（默认 `4-0060`）、`-seed`（首次启动播种演示场景，默认 true）。

首次启动自动播种一个完整演示：旧会话 `sess-demo-0001` 已封存只读，
包含 3 个目标、5 条上下文、6 条记忆、4 个检查点、5 条权限快照；
演示包 `pkg-demo`（实际 ID 随机）状态为 `sealed`，版本 mock 报告 **5 项变化**
（模型 `relay-coder-model 1.8.0→1.9.2`、`codex-cli 0.167.2→0.168.3`、
`web-search 1.1.0→1.2.0`、新增 `playwright-shot 1.0.0`、移除 `legacy-http-client 2.0.0`；
`apply-patch`、`shell-exec` 一致）。23 个条目中 19 个允许恢复、4 个隔离。

## 测试与冒烟

```bash
GOTOOLCHAIN=local /home/hj/go124/go/bin/go test ./...          # 领域/服务/HTTP/mock 全量测试
GOTOOLCHAIN=local /home/hj/go124/go/bin/go test -race ./...   # 竞态检测
bash scripts/smoke.sh                                          # 端到端冒烟（临时目录 + 随机端口）
```

`scripts/smoke.sh` 会构建二进制、临时启动服务，走完
「建会话 → 写五类数据 → 打包 → 封存（旧会话 409 只读）→ 无版本确认被 409 拦截 →
带版本确认再确认 → 恢复并校验 JSON 落盘 → 页面状态 → 诊断导出 → 演示包版本 diff」全流程。

## HTTP 接口

身份通过请求头标识：`X-Actor-Role`（`source` 旧会话 / `receiver` 接收方 / `operator` 操作者，缺省按 `operator/console`）与 `X-Actor-Id`。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/` | 交接控制台（会话、交接包、诊断文件清单） |
| GET | `/handover/{id}` | 交接页（服务端渲染：五要素、版本差异、确认/恢复操作、裁决总表、诊断） |
| GET | `/export/handover/{id}.html` | 交接页静态 HTML 快照（同模板、无操作态） |
| GET | `/static/{file}` | 内嵌 CSS/JS |
| GET | `/healthz` | 健康检查（含 Go 版本） |
| GET | `/api/sessions` / `POST /api/sessions` | 会话列表 / 新建活动源会话（body `{"title":"..."}`） |
| GET | `/api/sessions/{id}` | 会话详情（含 `status`、只读信息） |
| POST | `/api/sessions/{id}/goals` | 新增目标（`Goal` JSON；标题必填） |
| POST | `/api/sessions/{id}/context` | 新增上下文（`key`/`summary` 必填） |
| POST | `/api/sessions/{id}/memories` | 新增记忆（`scope` ∈ `preference`/`task_fact`/`temp_context`） |
| POST | `/api/sessions/{id}/checkpoints` | 新增检查点（`title`/`summary` 必填，`seq` 自动） |
| POST | `/api/sessions/{id}/permissions` | 新增权限条目 |
| GET | `/api/packages` | 交接包列表 |
| POST | `/api/sessions/{id}/packages` | 组装草稿包（body `{"title":"...","note":"..."}`） |
| GET | `/api/packages/{id}` | 包全文（五要素 bundle + 逐条目 decisions + 哈希 + 版本基线） |
| POST | `/api/packages/{id}/seal` | 封存：计算内容哈希、固化版本指纹、**源会话转只读** |
| GET | `/api/packages/{id}/version-diff` | 本地 mock 实时版本差异报告（含指纹） |
| POST | `/api/packages/{id}/confirm` | 接收方重新确认（见下） |
| POST | `/api/packages/{id}/restore` | 按允许清单恢复到新会话，返回 `RestoreReport` |
| GET | `/api/packages/{id}/page` | 交接页视图模型 JSON（与 `artifacts/handover-page.json` 的 `page` 同源） |
| GET | `/api/audit?packageId=` | 审计事件（封存/只读拦截/确认/漂移拦截/恢复/导出） |
| GET | `/api/diagnostics` | 诊断信息（服务、Go 版本、计数、JSON 文件清单） |
| POST | `/api/diagnostics/export` | 重新导出 `artifacts/handover-page.json` / `.html`（body 可选 `{"packageId":"..."}`） |

状态码约定：`400` 参数错误；`404` 不存在；`403` 权限不足；`409` 只读/未封存/未确认/已恢复/版本再确认闸门。
版本闸门的 409 响应体额外携带 `code`（`version_reconfirm_required` / `version_drift`）与完整 `versionDiff`。

## 端到端示例

```bash
BASE=http://127.0.0.1:18090

# 1) 用演示包走完整接收流程（先取包 ID）
PID=$(curl -s $BASE/api/packages | python3 -c 'import sys,json;print(json.load(sys.stdin)["packages"][0]["id"])')

# 2) 查看本地 mock 版本差异（5 项变化）
curl -s $BASE/api/packages/$PID/version-diff | python3 -m json.tool

# 3) 未勾选版本确认 -> 409 version_reconfirm_required（响应带 versionDiff）
curl -s -i -X POST $BASE/api/packages/$PID/confirm \
  -H 'X-Actor-Role: receiver' -H 'Content-Type: application/json' \
  -d '{"receiverId":"recv-1","acknowledge":true}'

# 4) 接收方显式重新确认，并承认版本差异
curl -s -X POST $BASE/api/packages/$PID/confirm \
  -H 'X-Actor-Role: receiver' -H 'Content-Type: application/json' \
  -d '{"receiverId":"recv-1","acknowledge":true,"acknowledgeVersionChanges":true,"note":"已核对"}'

# 5) 恢复：仅 19 项允许数据进入新会话，4 项隔离（含缺授权的密钥记忆、显式拒绝的私人缓存、含凭据权限条目）
curl -s -X POST $BASE/api/packages/$PID/restore \
  -H 'X-Actor-Role: receiver' -H 'Content-Type: application/json' \
  -d '{"receiverId":"recv-1"}' | python3 -m json.tool

# 6) 旧会话已只读：任何写入都是 409
curl -s -i -X POST $BASE/api/sessions/sess-demo-0001/goals \
  -H 'X-Actor-Role: source' -H 'Content-Type: application/json' -d '{"title":"迟到的目标"}'

# 7) 打开交接页 / 诊断数据结果
open $BASE/handover/$PID        # 或浏览器访问
cat artifacts/handover-page.json | python3 -m json.tool | less
```

也可以从零创建会话与五类数据再打包，`scripts/smoke.sh` 即这条路径的可执行版本。

## 恢复授权模型

每条可打包记录带 `policy`：

- `{"mode":"allow"}`（或空）：默认允许恢复；
- `{"mode":"scope","requiredScope":"memory.secret.read"}`：接收方本地 mock 授权集合必须包含该 scope；
- `{"mode":"deny","reason":"..."}`：显式隔离，永不离开旧会话；
- 权限快照条目特殊处理：以**只读清单（manifest）**恢复需要 `permission.snapshot.restore`；
  凡 `containsCredential=true` 的条目（如 mock 令牌引用）一律按 `credential_material_excluded` 隔离，
  恢复出的权限记录 `manifestOnly=true`，**不会**给新会话授予任何真实权限。

接收方授权来自 `internal/mockenv` 的确定性目录（页面底部以 badge 列出），
请求体无法自行扩权；测试可通过 `mockenv.Provider.SetReceiverGrants` / `SetReceiver`
模拟收窄授权或确认后版本漂移。

## 目录结构

```
cmd/handover/main.go              入口：flag、种子、启动即导出诊断结果、优雅关停、端口回退
internal/domain/                  领域类型、状态枚举、哨兵错误、ID/哈希（纯标准库）
internal/store/store.go           JSON 文件存储：读写锁 + 临时文件/fsync/rename 原子写 + 清单
internal/mockenv/                 本地 mock：模型/工具版本目录、接收方授权、semver 差异引擎
internal/handover/                核心服务：
  service.go                      装配、加载/持久化、审计、查询
  sessions.go                     会话与五类数据写入 + 旧会话只读闸门
  package.go                      五要素组装、逐条裁决、封存哈希、版本报告
  policy.go                       allow/scope/deny 策略引擎与权限快照特例
  confirm.go                       接收方再确认、版本闸门、指纹漂移检测、受控恢复
  restore_copy.go                  仅把允许条目复制进新会话（新 ID + originId 溯源）
  seed.go                         4-0060 演示场景播种
  service_test.go                  生命周期/只读/闸门/授权/漂移/窄授权测试
internal/web/                     HTTP 层：路由、JSON API、服务端渲染模板、静态资源、诊断导出
  templates/index.html            交接控制台
  templates/handover.html          交接页（五要素 + 版本差异 + 确认/恢复 + 裁决 + 诊断）
  static/style.css, static/app.js 样式与渐进增强交互（fetch 调用 API）
  server_test.go                   HTTP 端到端测试（含导出文件断言）
scripts/smoke.sh                  端到端冒烟脚本
artifacts/                        任务诊断数据结果目录（harness 保留）：
  handover-page.json              交接页视图模型 + 诊断（服务启动/状态变更时生成）
  handover-page.html              交接页静态快照
```

## JSON 数据文件（`-data` 目录）

| 文件 | 留存内容 |
| --- | --- |
| `goals.json` | 目标（含策略、状态、恢复溯源 `originId/restoredPackageId`） |
| `memories.json` | 记忆（`preference` / `task_fact` / `temp_context` 三作用域） |
| `checkpoints.json` | 检查点（序号、摘要、关联产物） |
| `contexts.json` | 上下文条目（仓库、harness、runbook、私人备注等） |
| `permissions.json` | 源会话权限快照条目；恢复后追加 `manifestOnly=true` 的只读清单 |
| `sessions.json` | 源/接收会话与 `active`/`read_only` 状态、只读来源包 |
| `packages.json` | 交接包聚合：五要素 bundle、逐条 decisions、内容哈希、版本基线/指纹、状态 |
| `confirmations.json` | 接收方重新确认记录（含版本确认标志与指纹） |
| `restores.json` | 恢复报告（计数、裁决、写入集合、隔离 ID、接收会话） |
| `audit.json` | 追加式审计：创建/组装/封存/只读/只读拦截/确认/版本拦截/漂移/恢复/导出 |

## 关键设计说明

- **封存即只读**：包状态 `draft → sealed → confirmed → restored`；`seal` 是唯一把源会话
  置为 `read_only` 的动作，之后所有源会话写路径在同一把存储写锁内检查并拒绝，
  拒绝事件本身也落审计，形成完整的「交接后旧会话只读」证据链。
- **版本再确认双闸门**：确认时校验「差异存在则必须显式 ack」；恢复时比对确认记录的
  差异指纹与当前 mock 报告，确认后任何版本坐标变化（含改回）都会以 `version_drift`
  拦截，要求重新确认。mock 的 `Provider` 可在测试中替换 receiver 画像模拟漂移。
- **恢复不扩权、不复制凭据**：恢复裁决在恢复时刻按接收方当前 mock 授权重算；
  允许的记录以新 ID 写入接收会话并保留 `originId`；权限快照只落只读 manifest；
  含凭据材料的条目一律隔离。
- **诊断结果与页面同源**：`handover.html` 与 `handover-page.json` 都由
  `web.BuildPageView` 的同一视图模型生成，保证「交接页」与「保留诊断信息的数据结果」一致；
  导出采用原子写，失败只记录日志、不破坏主状态机。
- **标准库与可验证性**：无 `go.sum`、无第三方依赖；`go test ./...` 覆盖
  19/4 裁决计数、只读 409、版本 ack 闸门、漂移再确认、空授权收窄为 5/18、
  恢复落盘计数与 manifest 无凭据泄漏、HTTP 页面关键文案与导出文件等；
  `scripts/smoke.sh` 在干净临时目录验证完整 HTTP 流程。

## 常用检查

```bash
/home/hj/go124/go/bin/gofmt -l cmd internal        # 应为空
GOTOOLCHAIN=local /home/hj/go124/go/bin/go vet ./...
GOTOOLCHAIN=local /home/hj/go124/go/bin/go test ./...
bash scripts/smoke.sh
```
