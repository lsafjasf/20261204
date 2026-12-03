# indexhealth — 索引健康检查、重建计划与切换闸门

用 Go 1.24 标准库实现的索引健康巡检工具：核对**文档数、分片数、内容哈希、权限标签、孤儿片段**，
发现差异后生成有序的**重建计划**，支持**按差异逐项修复**；切换活动索引前强制对比
**文档数、片段数、内容哈希**三项闸门；内置本地 mock 承载内容比对结果，并提供中文**健康页**。

## 需求覆盖

| 要求 | 实现 |
| --- | --- |
| 文档数核对 | `internal/health/checker.go` 对比语料 `corpus/docs` 与 `index/manifest.json#documents` 计数 |
| 分片数核对 | 对比 `corpus/topology.json` 的期望分片与清单分片 |
| 内容哈希 | `crypto/sha256` + `encoding/hex`（`internal/contenthash`），逐文档重算并比对 |
| 权限标签 | 集合级比对（顺序无关），检出缺失/多余标签 |
| 孤儿片段 | 扫描 `index/segments/*.seg.json`，找出磁盘存在但无分片引用的片段；另查引用但缺失的片段文件与成员漂移 |
| 差异 → 重建计划 | `internal/plan` 把台账差异映射为 P-01…P-08 有序步骤，写入 `reports/rebuild-plan.json` |
| Go 1.24 标准库 | `go.mod` 声明 `go 1.24`，零第三方依赖；计数/哈希/孤儿扫描/JSON/HTTP 全部用标准库 |
| 内容比对本地 mock | `internal/mock` 提供 `net/http/httptest` 本地 mock（`POST /v1/content/compare`），夹具在 `data/mock/content_compare.json`，检查器经 HTTP 客户端调用 |
| 切换前三元校验 | `EvaluateGate` 对比文档数、可读片段数、内容哈希（含 mock 结论），全过才允许 `switch` 原子更新 `state/active.json` |
| 健康页 | `indexhealth serve` 启动 `net/http` 服务，`/` 为中文健康页（列出全部核对项、mock 结果、差异清单、计划与操作按钮），`/api/*` 为 JSON API |
| 逐项修复 | `repair --diff D-00x`、`repair --all`、`repair --plan`；Web 页与 `POST /api/repair` 同样支持 |
| JSON 留痕 | `reports/differences.json`（差异清单台账，含 open/fixed 生命周期）、`reports/rebuild-plan.json`（重建计划）、`reports/health-report.json`、`reports/gate-report.json`、`reports/switch-receipt.json`、`reports/repair-log.jsonl` |

## 快速开始

```bash
make build          # 构建 bin/indexhealth
make seed           # 生成确定性夹具场景到 data/（已随仓库提供，可重复执行复位）
make check          # 健康检查，写 reports/differences.json 与 health-report.json
make plan           # 生成 reports/rebuild-plan.json
make validate       # 只跑切换闸门（有差异时退出码 3）
make repair         # 逐项修复全部差异（等价 repair --all）
make switch         # 闸门通过后原子切换活动索引
make serve          # 打开 http://127.0.0.1:8080/ 查看健康页
make test           # go test ./...（含 -race 可手动执行 go test -race ./...）
```

也可以直接用 `go run ./cmd/indexhealth <子命令>`，默认 `--root data --reports reports`。

```bash
go run ./cmd/indexhealth check --strict     # 有未修复差异时退出码 3（CI 用）
go run ./cmd/indexhealth repair --diff D-003
go run ./cmd/indexhealth serve --addr 127.0.0.1:18080
```

## 种子场景（开箱即见 8 项差异）

`seed` 写入 8 篇语料文档、3 分片 / 4 片段的期望拓扑，并在在线索引中埋入覆盖全部类别的缺陷：

| 差异 ID | 类别 | 范围 |  planted 现象 | 修复动作 |
| --- | --- | --- | --- | --- |
| D-001 | `doc_count` | `index` | 语料 8 篇，索引 7 篇，`doc-008` 未入索引 | `reconcile_documents` 补齐文档与归属 |
| D-002 | `shard_count` | `index` | 期望 3 分片，清单多了空分片 `shard-9`（4 vs 3） | `reconcile_shards` 移除多余分片 |
| D-003 | `content_hash` | `doc:doc-003` | 语料正文已更新，索引仍是旧 SHA-256；mock 判 `modified` | `rehash_document` 重算哈希与片段校验和 |
| D-004 | `permission_label` | `doc:doc-002` | 缺少标签 `team:infra` | `sync_permission_labels` |
| D-005 | `permission_label` | `doc:doc-007` | 多出失效标签 `legacy` | `sync_permission_labels` |
| D-006 | `segment_membership` | `segment:seg-004` | 片段成员只有 `doc-007`，缺 `doc-008` | `rebuild_segment_membership` 按拓扑重写 |
| D-007 | `missing_segment` | `segment:seg-003` | 清单引用但 `seg-003.seg.json` 文件缺失 | `restore_segment` 依据拓扑重建 |
| D-008 | `orphan_segment` | `segment:seg-orphan-01` | 磁盘存在孤儿片段，无分片引用 | `remove_orphan_segment` 删除文件 |

完整闭环：`check`（8 项 open、闸门 FAIL）→ `plan`（P-01…P-08）→ 逐项/全部修复 →
`check` 全部一致、闸门 PASS → `switch` 原子更新 `data/state/active.json` 并写回执。
所有验证均在 `go test ./...` 中覆盖（临时目录种子 + 进程内 mock + HTTP 页面）。

## 目录结构

```
cmd/indexhealth/        CLI 入口（seed/check/plan/repair/validate/switch/serve）
internal/model/         领域类型：Document/Topology/Manifest/Diff/Plan/Gate/Receipt
internal/contenthash/   SHA-256 内容哈希与片段校验和（标准库）
internal/store/         本地 JSON 工作区读写、原子替换（temp+rename）
internal/mock/          本地内容比对 mock：夹具 + HTTP 服务 + HTTP 客户端
internal/health/        五项健康核对 + 片段完整性 + 切换闸门
internal/plan/          差异台账 -> 有序重建计划（P-01…P-08）
internal/repair/        逐差异修复执行器（幂等，直接改本地索引文件）
internal/service/       编排：台账合并与稳定 D-ID、报告落盘、修复/切换事务
internal/web/           健康页（html/template）与 JSON API、表单/API 动作
internal/seed/          确定性夹具场景（含 8 项 planted 差异）
internal/testenv/       测试辅助：临时目录 + mock + service
data/                   种子工作区（corpus/ index/ mock/ state/）
reports/                差异清单、重建计划、健康报告、闸门/切换回执、修复审计
```

## 健康页与 HTTP API

`make serve`（默认 `127.0.0.1:8080`，可用 `--addr` 修改）：

- `GET /`：中文健康页，展示总体状态、六项核对卡片、切换闸门、mock 比对表、
  差异台账（每项带“修复 D-xxx”按钮）、重建计划步骤与“全部修复 / 执行计划 / 切换”操作。
- `GET /api/health`：实时运行检查并返回完整 `HealthReport`（含闸门与 mock 比对）。
- `GET /api/differences`：`reports/differences.json` 台账。
- `GET /api/plan`：`reports/rebuild-plan.json` 计划。
- `GET /api/active`：当前活动指针 `data/state/active.json`。
- `POST /api/repair`：JSON 体 `{"diff_id":"D-003"}` 或 `{"all":true}` 或 `{"plan":true}`。
- `POST /actions/repair|repair-all|plan|switch`：页面表单动作，303 回跳首页并带结果提示。

CLI 启动时若未传 `--mock-url`，会自动在进程内启动 mock（随机本地端口）并从
`data/mock/content_compare.json` 加载比对基线；也可用 `--mock-url http://host:port`
对接外部 mock。mock 的 `POST /v1/content/compare` 以夹具中的期望哈希为基线，
按索引实际上报哈希返回 `equal / modified / missing`，因此修复重算后再次比对会转为 `equal`。

## JSON 产物

- `reports/differences.json`：差异清单。每条含稳定 `id`（D-001…，跨多次检查按
  `kind+scope` 保持不变）、`kind`、中文 `category`、`scope`、`expected/actual`、
  `message`、`fix_action`、`status`（`open/fixed`）、时间戳与修复备注；
  重新检查后消失的差异自动标记 `fixed`。
- `reports/rebuild-plan.json`：重建计划。步骤含 `seq/id/action/title/target`、
  关联 `diff_keys/diff_ids`、`cli` 提示与 `status`；修复后步骤状态随台账刷新。
- `reports/health-report.json`：最近一次检查快照（核对行、mock 比对、闸门、活动指针）。
- `reports/gate-report.json`：三元闸门结果；`reports/switch-receipt.json`：切换回执
  （拒绝时 `switched:false` 并附失败项，成功时含新旧指针与闸门）。
- `reports/repair-log.jsonl`：每次修复动作的追加审计记录。

## 切换语义

`switch`（以及页面“切换活动索引”按钮）先运行闸门：
1. `doc_count`：语料文档数 == 清单文档记录数；
2. `segment_count`：拓扑片段数 == 清单引用且文件可读的片段数；
3. `content_hash`：每篇语料 SHA-256 与索引记录一致，且 mock 比对无 `modified/missing`。

任一不满足则拒绝切换（CLI 退出码 3，写 `switched:false` 回执），`state/active.json`
保持 `validated:false`；全部通过后用临时文件 + `rename` 原子写入活动指针
（`validated:true` 并内嵌闸门结果），再刷新重建计划状态。

## 测试与校验

```bash
gofmt -l cmd internal      # 无输出
go vet ./...
go test ./... -count=1
go test -race ./...        # 已验证通过
```

测试覆盖：SHA-256 标准向量与片段校验和稳定性、mock 比对结论推导、
种子场景的 8 项差异计数与闸门失败、切换前拒绝、单项修复（D-008）、
`RepairAll`/`ApplyPlan` 后健康且闸门通过并成功切换、健康页内容与 API、
Web 修复动作与表单拒绝重定向。

## 备注

- 模块路径 `github.com/lsafjasf/20261204/indexhealth`，`go.mod` 仅含 `go 1.24`，无第三方依赖；
  在 Go 1.24+ 工具链均可构建（当前环境使用 Go 1.27 验证）。
- `data/` 是可重复生成的确定性夹具；执行 `seed` 会把工作区复位为带差异的初始状态。
- `bin/` 与 `*.test` 已在 `.gitignore` 中忽略。
