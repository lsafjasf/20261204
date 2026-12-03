# 多来源资料字段归一服务（Go 1.24 标准库）

把不同来源资料的**标题、版本、生效期、作者、权限**五个字段归一到统一模型。
归一候选与字段别名全部来自仓库内本地 mock（`mock/*.json`）；服务只用 Go 1.24
标准库（`net/http`、`html/template`、`encoding/json`、`embed`、`crypto/sha256` 等），
`go.mod` 声明 `go 1.24`，无任何第三方依赖。

## 需求落点

- **统一模型**：`internal/model/model.go` 的 `UnifiedDocument` / `FieldResult`，五字段固定顺序，
  每个字段保留逐来源的原始值、归一值、状态与映射轨迹。
- **Go 1.24 标准库服务**：`main.go` + `internal/web`，`go run .` 即启动 HTTP 服务，
  同时提供 CLI（`init` / `recompute` / `verify`）。
- **候选取自本地 mock**：`mock/sources.json`（3 个来源、5 篇文档）与
  `mock/mappings.json`（规范 r1：15 条字段别名 + 5 条归一规则 + 候选字典）；
  `mock/mappings-v2.json` 是规范演进 r2。
- **缺失字段保留原值**：来源缺原生字段记 `field_absent`；候选未命中/解析失败时
  归一值直接等于原始值并标 `unmapped`（如 `guest`、r1 的 `审计`）。
- **冲突字段并列展示来源**：跨来源归一值不一致时字段状态为 `conflict`，
  文档页以并列卡片 + 逐来源核对表展示每个来源的原始值/归一值/映射依据，不自动覆盖。
- **规范变化只重算受影响文档**：`internal/normalize/diff.go` 对别名、过程规则、
  字典令牌三个粒度做 diff；按 `(字段, 原始令牌)` 依赖定位受影响文档。
  r1→r2 仅 `DOC-002`（`rw` 改档）与 `DOC-005`（新增 `审计` 候选）被重算，其余 3 篇保持原结果。
- **历史映射不得被静默覆盖**：每次运行追加 `data/history/runs.jsonl` 与
  `data/history/mapping_events.jsonl`（只追加、单调序号）；`data/state/results.json`
  内保存每个规范版本的完整快照，未重算文档仍携带 r1 结果与指纹。
- **文档页是可核对的服务结果**：页面与 `/api/docs/{id}` 同源于一份结果；
  每篇文档带 SHA-256 内容指纹，`/api/docs/{id}/verify` 与 `go run . verify`
  按该文档产出时的规范快照重算比对。文档页加载时自动核对并显示徽章。
- **显示字段映射来源**：每个来源-字段的映射都带 `MappingRef.Source` 指针
  （如 `mock/mappings.json#rules/rule.permission.dict#perm.read`）与规范版本，
  页面有“映射来源指针”和 mock 候选命中表。
- **缺失与冲突来源 JSON 留存**：`data/reports/missing.json`、`data/reports/conflicts.json`
  由服务每次运行刷新写入（原子替换），历史逐字段决策在 JSONL 中永久追加。

## 快速开始

要求 Go 1.24+（本机已验证 `/home/hj/go124/go/bin/go` = go1.24.4；默认 `go` 为 1.27 也可构建）。

```bash
# 一键端到端演示（初始化 r1 -> 核对 -> r2 增量重算 -> 再核对 -> 启动服务 :18080）
bash scripts/demo.sh

# 或手动分步
go run . init                       # 用 mock/mappings.json(r1) 全量初始化 ./data
go run . verify                     # 重算并核对全部指纹
go run . recompute --spec v2        # 切换 mock/mappings-v2.json，增量重算 DOC-002/DOC-005
go run . verify                     # 混合 r1/r2 版本下仍全部核对通过
go run . serve --addr :8080         # 启动服务（无子命令时默认就是 serve）
```

打开 <http://127.0.0.1:8080/>：

- `/` 文档总览：五字段状态徽章、规范版本、指纹、最近运行、规范切换按钮。
- `/docs/DOC-002` 冲突详情：权限三来源 `admin / read / rw→read-write` 并列、映射来源与候选。
- `/docs/DOC-003` 标题冲突（`数据分类分级指南` vs `数据分类分级指引(试行)`）。
- `/docs/DOC-004` 缺失（wiki 无作者、OA 无权限）与未命中原值 `guest`。
- `/docs/DOC-005` r1 版本缺失 + `审计` 未命中；r2 后 `审计→audit`。
- `/reports/missing`、`/reports/conflicts`、`/history` 留存与审计页。

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 健康检查（含 Go 版本、`stdlibOnly`） |
| GET | `/api/state` | 数据目录、当前规范、各 JSON 文件绝对路径 |
| GET | `/api/specs` | 本地 mock 中可用规范版本与别名/规则/候选数量 |
| GET | `/api/docs` | 文档列表（各字段状态、缺失/冲突计数、指纹） |
| GET | `/api/docs/{id}` | 单篇统一结果完整 JSON（服务结果） |
| GET | `/api/docs/{id}/verify` | 按产出规范快照重算并比对指纹 |
| GET | `/api/verify` | 全部文档核对 |
| GET | `/api/reports/missing` | 缺失/未命中报告（同 `data/reports/missing.json`） |
| GET | `/api/reports/conflicts` | 冲突来源报告（同 `data/reports/conflicts.json`） |
| GET | `/api/history/runs` | 全部运行摘要 |
| GET | `/api/history/events?doc=DOC-002` | 只追加的逐字段映射事件 |
| POST | `/api/recompute` | 增量重算，body：`{"spec":"v2"}` 或 `{"specVersion":"2026.12.04-r2"}` 或 `{"specPath":"/path/to/spec.json"}` |
| POST | `/recompute` | 页面表单入口（`spec=v1|v2`），完成后 303 回总览并带摘要 |

示例：

```bash
curl -s localhost:8080/api/docs/DOC-002 | jq '.fields.permission'
curl -s -X POST localhost:8080/api/recompute -H 'Content-Type: application/json' -d '{"spec":"v2"}'
```

## 留存文件（`--data-dir`，默认 `data/`）

- `data/state/results.json`：当前服务状态——活跃规范、**每个规范版本的完整快照**、全部文档结果（含指纹）。
- `data/reports/missing.json`：缺失（字段缺席）与未命中（候选缺失、保留原值）来源条目。
- `data/reports/conflicts.json`：每个冲突字段及其全部来源侧（原始值/归一值/状态）。
- `data/history/mapping_events.jsonl`：每条“文档×字段×来源”的映射决策，含序号、运行 ID、规范版本、候选 ID 与来源指针；只追加。
- `data/history/runs.jsonl`：每次 init/recompute 的运行摘要、diff 变化、重算/跳过清单与报告计数。

删除 `data/` 或使用 `init --force` 可重建演示数据；`go test` 使用 `t.TempDir()`，不写仓库 `data/`。

## 代码结构

```
main.go                     CLI 分发、mock 加载（磁盘 mock/ 优先，go:embed 兜底）、HTTP 启动
mock/sources.json           本地 mock：3 来源 × 5 文档的原生字段数据
mock/mappings.json          规范 r1：字段别名 + text/semver/period/dict 规则与归一候选
mock/mappings-v2.json       规范 r2：权限令牌修订（rw 拆档、新增审计）
internal/model              统一模型、规范、报告、历史事件、状态类型
internal/mockdata           mock JSON 加载与规范解析（逻辑名/版本/外部路径）
internal/normalize          归一引擎、文本/版本/生效期解析、规范 diff、增量影响分析、指纹
internal/store              JSON 原子写、JSONL 只追加、报告/历史读取
internal/service            初始化、增量重算编排、报告构建、指纹核对
internal/web                net/http 路由、JSON API、embed HTML 模板与页面
internal/**/*_test.go       引擎预期、增量历史、HTTP 端到端测试
scripts/demo.sh             一键端到端演示
```

## 规范演进与增量判定

规范变化通过 `DiffSpecs(old, new)` 分三层比较：

1. **别名层**：别名 ID/`(sourceId, rawField, field)` 变化 → 引用该别名的文档受影响。
2. **过程规则层**：`text` 步骤、`period` 格式/分隔符、`semver` 配置的行为签名变化
   （来源指针、说明文字等元数据不触发重算）→ 含该字段的文档受影响。
3. **候选令牌层**：字典按 `字段 + 归一化令牌` 建索引，候选新增/删除/改 canonical
   精确到令牌 → 只有原始值命中该令牌的文档受影响；新候选也能覆盖此前 `unmapped` 的原值。

此外，原始 mock 文档哈希变化（`SourceHash`）也会把对应文档纳入重算。
未受影响文档的结果对象原样保留（含旧规范版本与旧指纹）；受影响文档产生新运行 ID 与新事件，
旧事件永不修改或删除。需要新增规范版本时，复制 `mock/mappings.json` 为 `mappings-v3.json`
并在 `internal/mockdata/mockdata.go` 的 `specFiles` 登记，或直接用 `--spec-path` /
`{"specPath":...}` 加载外部规范。

## 测试与校验

```bash
go test -count=1 ./...      # 引擎/服务/HTTP 测试（含 r1 预期、r2 影响集 {DOC-002,DOC-005}、历史并存）
go test -race ./...         # 竞态检测
go vet ./... && gofmt -l .
```

已在 go1.24.4 下验证：`go build ./...`、`go vet ./...`、`go test -race ./...` 全部通过；
`scripts/demo.sh` 全流程与全部页面/API（含 POST 重算、表单 303、404/400）已实际核对。
