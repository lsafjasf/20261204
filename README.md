# contractgate · 结构化输出契约发布兼容性流水线

在发布结构化输出契约 `support-triage@1.0.0 → 2.0.0` 之前，对**旧提示词、调用方、解析器**三类
遗留角色做兼容性检测；Schema 差异与失败字段全部由**本地 mock** 产出，契约校验完全交给
**Go 1.24 标准库**（`encoding/json` / `html/template` / `net/http` / `sync` / `os`，零第三方依赖）。
发布前生成字段映射、必填项与枚举变更报告；运行中的请求在入口绑定原契约快照，切流不影响在途请求；
迁移后校验失败可回滚到 v1 指针；迁移页由运行结果渲染，并显式展示兼容性失败字段；
旧提示词/调用方/解析器版本写入 JSON 文件。

## 需求对照

| 需求 | 实现 | 产物 / 验证 |
|---|---|---|
| 发布前检测旧提示词、调用方、解析器兼容性 | `internal/compat/checker.go` 扫描 `mock/*.json` 共 10 个角色 | `report/compat-report.json`、`report/compat-report.md` |
| 契约兼容性交给 Go 1.24 标准库 | `internal/contract/validate.go`（schema 走查 + `DisallowUnknownFields` 严格解码 + 枚举 `UnmarshalJSON`）；`go.mod` 声明 `go 1.24`，用 `go1.24.4` 构建测试 | `make test`、`make demo`（输出 toolchain=go1.24.4） |
| Schema 差异与失败字段用本地 mock 产出 | `contracts/triage-v1.json`、`triage-v2.json`、`migration-mapping.json` + `mock/` 三类角色样例 | `mock/README.md`；报告 `schema_diff`、`findings` |
| 发布前生成字段映射、必填项、枚举变更报告 | `internal/contract/diff.go` + `internal/report/markdown.go` | `report/compat-report.md` 第 2–4 节、JSON `schema_diff`/`mapping` |
| 运行中的请求绑定原契约 | `internal/gateway/registry.go` 的 `Flight` 持有不可变契约快照；`flight.go` 演示切流前后追踪 | `report/migration.html` 时间线；`internal/gateway/registry_test.go` |
| 迁移失败可回滚 | `internal/migration/scenario.go` 注入 canary 失败 → `Registry.SetActive(v1)`；`RunDemo` 同时跑成功与回滚演练 | `report/migration-state-rollback.json`、页面“迁移失败回滚记录” |
| 迁移页由结果输出 | `internal/report/page.go` 用 `html/template` + `go:embed` 模板，数据全部来自结果 | `report/migration.html`；`contractgate serve` 的 `/migration` 实时渲染 |
| 显示兼容性失败字段 | 页面“兼容性失败字段”表（阶段/角色/版本/字段路径/错误码/级别/实际值/期望/映射可解/说明） | `report/migration.html`；API `GET /api/report` |
| 旧提示词、调用方、解析器版本写入 JSON | `internal/compat/versions.go` | `artifacts/compat-versions.json` 与 `report/compat-versions.json` |

## 快速开始

```bash
# 优先使用本机 Go 1.24.4（/home/hj/go124/go/bin/go），否则回退 PATH 上的 go
make test          # 全部单元测试（含契约 diff、校验、映射、飞行绑定、回滚）
make demo          # 构建并运行完整流水线，生成全部报告与迁移页
make smoke         # 测试 + demo + 启动 HTTP 网关并 curl 验证 /healthz /api/validate /migration
make serve         # 启动控制台 http://127.0.0.1:18096/migration
```

也可以直接运行子命令：

```bash
/home/hj/go124/go/bin/go run ./cmd/contractgate check
/home/hj/go124/go/bin/go run ./cmd/contractgate demo
/home/hj/go124/go/bin/go run ./cmd/contractgate migrate --scenario rollback
/home/hj/go124/go/bin/go run ./cmd/contractgate serve --addr 127.0.0.1:18096
```

## 当前 mock 盘点结论（可由 `go test ./...` 复现）

- 10 个旧角色：提示词 3、调用方 4、解析器 3。
- 1 个原生兼容 v2（`caller-analytics-v2@2.0.0`）。
- 7 个经字段映射适配器后兼容（更名/枚举映射/对象化/嵌套提升均可自动完成）。
- 2 个必须升级：`prm-triage-legacy@0.4.1` 使用 v1 枚举外的 `critical`/`angry` 且缺新必填项；
  `caller-mobile-ios@5.1.0` 样例过简，缺少 v2 必填的 `locale` 与 `owner`。
- Schema 破坏性差异 13 项；失败字段覆盖 14 个不同路径（`ticket_id`、`priority`、`category`、
  `sentiment`、`confidence`、`tags`、`assignee`、`estimated_hours`、`metadata` 等）。

## 目录结构

```
contracts/
  triage-v1.json              旧契约 Schema（字段/必填/枚举/范围）
  triage-v2.json              新契约 Schema
  migration-mapping.json      v1→v2 字段映射、枚举映射、转换类型、回滚策略
mock/
  prompts.json                旧提示词版本 + 模板 + 样例产出（3）
  callers.json                调用方版本 + 请求头 + 抓包样例（4）
  parsers.json                解析器版本 + 读取字段 + 原始输出样例（3）
  README.md                   mock 设计说明
internal/
  contract/                  契约模型、Diff 引擎、encoding/json 校验器、v1/v2 类型与枚举
  mapping/                    声明式 v1→v2 适配器（rename/enum_map/lift/对象化）
  mockdata/                   本地 mock 加载器
  compat/                     兼容性扫描、角色结论、失败字段汇总、版本清单
  gateway/                    契约注册表、版本绑定 Flight、net/http 网关与迁移页路由
  migration/                  编排：检测→报告→切流→在途追踪→校验→回滚；demo/CLI 入口
  report/                     JSON/Markdown 报告、html/template 迁移页模板与渲染
cmd/contractgate/main.go      CLI：check / demo / migrate / serve
scripts/demo.sh               一键冒烟（测试 + demo + HTTP 校验）
report/                       运行产物（生成）
artifacts/compat-versions.json 旧角色版本 JSON（生成副本）
```

## 关键设计

- **标准库契约校验**：`ValidateDocument` 先把文档解码为 `any`（`UseNumber`），按 Schema 树
  聚合全部字段级失败；`StrictDecode` 用 `Decoder.DisallowUnknownFields()` 解码到 `TriageV1`/`TriageV2`，
  枚举类型实现 `UnmarshalJSON`，让 Go 标准库本身执行契约约束。
- **映射适配器**：`mapping.Apply` 按映射声明做 `rename`、`rename_enum_map`、`enum_map`、`lift`、
  `string_to_owner`、`number_to_estimate`；无法映射的枚举保留原值并告警，由 v2 校验再次拦截，
  因此“映射可解”与“必须升级”都有字段级证据。
- **在途请求绑定原契约**：`Registry.BeginFlight(id, version)` 把不可变 `*Contract` 快照放进
  `Flight`；`SetActive(v2)` 只改注册表指针。demo 中 3 个 v1 飞行在 active=v2 期间仍按 v1 校验完成，
  切流后的新请求绑定 v2；`TestFlightBindsOriginalContractAcrossCutover` 固化该语义。
- **失败回滚**：回滚演练在切流与飞行完成后注入 canary 校验失败，编排器调用
  `Registry.SetActive("1.0.0")` 恢复指针并写入 `migration-state-rollback.json`；回滚是指针切换，
  不影响已绑定的飞行。
- **页面由结果输出**：`report/migration.html` 不是手写静态页，而是 `report.RenderHTML(PageData)`
  用嵌入模板从 `compat.Report` + 迁移视图渲染；`serve` 的 `/migration` 使用同一渲染器输出实时结果。

## HTTP 网关

```bash
make serve
curl -s http://127.0.0.1:18096/healthz
curl -s http://127.0.0.1:18096/api/contracts
curl -s -X POST http://127.0.0.1:18096/api/validate \
  -H 'Content-Type: application/json' \
  -d '{"contract":"2.0.0","document":{"ticket_id":"T-1","priority":"urgent"}}'
curl -s -X POST http://127.0.0.1:18096/api/cutover
curl -s -X POST http://127.0.0.1:18096/api/rollback
open http://127.0.0.1:18096/migration
```

## 生成产物说明

| 文件 | 内容 |
|---|---|
| `report/compat-report.json` | 完整结果：schema diff（字段/必填/枚举）、10 个角色结论、全部失败字段、版本清单、汇总 |
| `report/compat-report.md` | 发布前报告：字段映射表、必填项变更、枚举变更、角色结论、失败字段明细、版本清单 |
| `report/compat-versions.json` | 旧提示词/调用方/解析器版本（与 `artifacts/compat-versions.json` 相同） |
| `artifacts/compat-versions.json` | 版本 JSON 的 artifacts 目录副本 |
| `report/migration.html` | 迁移页：汇总卡片、失败字段表、映射/必填/枚举表、迁移时间线、在途绑定追踪、回滚记录、版本表 |
| `report/migration-state.json` | 成功发布状态（active=2.0.0）与时间线 |
| `report/migration-state-rollback.json` | 回滚演练状态（rolled_back，active=1.0.0）与回滚记录 |
| `report/demo-result.json` | demo 单次运行的完整结果（报告 + 两个迁移视图 + 产物路径） |

## 测试与校验

```bash
/home/hj/go124/go/bin/go test -race -count=1 ./...
/home/hj/go124/go/bin/go vet ./...
/home/hj/go124/go/bin/gofmt -l .
```

测试覆盖：Diff 的更名/必填/枚举推断、校验器多失败聚合与标准库严格解码、映射转换与未映射枚举、
mock 全量扫描结论与版本清单、切流/回滚下的飞行绑定、demo 产物与页面内容。
