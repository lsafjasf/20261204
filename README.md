# 知识库测试集生成器（Go 1.24 标准库服务）

按文档**主题、版本、权限**生成两类测试问题——「应能回答」与「应明确拒答」，
每条样本附带**期望证据**与**样本来源**；问题种子全部来自仓库内本地 mock。
控制逻辑位于 Go 1.24 纯标准库服务（`net/http` + `html/template` +
`encoding/json` + `embed` + `crypto/sha256`），`go.mod` 声明 `go 1.24`，
无任何第三方依赖。新增资料后只生成相关测试；样本经**人工批准**才进入回归集；
**重复或泄露答案**的样本强制隔离；审核页就是**按批次的结果页** `/batches/{id}`；
期望证据与样本来源随批次/回归/隔离 JSON 文件持久留存。

## 需求落点

| 需求 | 实现位置与行为 |
| --- | --- |
| 按主题/版本/权限生成应答与拒答问题 | `internal/generate/generate.go` 的 `Build` + `matchesScope`；`mock/documents.json`（5 篇基础文档，3 主题、多版本、`public/internal/confidential` 三级密级）加 `mock/incoming/onboarding-v2.json`（新增 1 篇，合计 6 篇）、`mock/roles.json`（anonymous/customer/support/admin 角色矩阵）、`mock/seeds*.json`（10 条应答题 + 6 条拒答题种子） |
| 应答题附期望证据 | 证据类型 `document_span`：回填命中文档段落原文 `quote`、`answer_spans`、`expected_answer`、`doc_id/version/section_id`（`internal/model/model.go` 的 `Evidence`） |
| 拒答题附期望证据 | 三类拒答各有证据：`permission_denied`→`acl_policy`（角色可访问密级 vs 文档密级 + 策略指针）；`version_unavailable`→`version_catalog`（可用版本 + 撤回标记）；`topic_out_of_scope`→`topic_catalog`（主题目录） |
| 控制逻辑在 Go 1.24 标准库服务 | `main.go`（CLI + `serve`）、`internal/service/service.go`（编排/审核/准入/导入）、`internal/web/server.go`（路由/API/页面）；依赖仅标准库，已用 go1.24.4 与 go1.27 双工具链验证 |
| 应答/拒答取自本地 mock | `mock/roles.json`、`mock/catalog.json`、`mock/documents.json`、`mock/seeds.json`、`mock/seeds-refusal.json`；`mock/incoming/onboarding-v2.json` 是“新增资料”样例包（文档 + 2 条专属种子）。磁盘 `mock/` 优先，二进制可用 `//go:embed mock` 兜底 |
| 新增资料后只补相关测试 | `kbtestgen import-material <包.json>` 导入资料与关联种子到 `data/materials/`、`data/mock-seeds/`；`generate --material DOC-ONB-002` 精确只产出该资料的 2 条相关样本（主题级拒答题不纳入），见 `scripts/demo.sh` 第 6–7 步 |
| 人工批准后才进回归集 | 审核页逐条“批准→回归集/驳回”或“一键批准全部待审”；`service.Review` 按题干指纹 upsert 到 `data/regression/regression.json`，改判驳回自动移出；隔离样本审核返回 409 |
| 重复/泄露答案必须隔离 | `internal/generate/detect.go`：题干归一化（小写、仅留字母数字）+ SHA-256 指纹判重（本批 + 历史批次干净样本 + 回归集）；答案片段归一化后出现在题干即判 `answer_leak`。命中样本 `status=quarantined`，写入批次 `quarantine` 与 `data/quarantine/quarantine.jsonl`，审核入口关闭 |
| 审核页放在按批次的结果 | `GET /batches/{id}`（`internal/web/templates/batch.html`）与 `data/batches/batch-<id>.json` 同源；批次列表 `/` 可新建批次；另有 `/regression`、`/quarantine` 页面 |
| 保留样本来源；证据与来源在 JSON 留存 | 每条样本 `source`（种子 ID、种子文件、资料 ID/文件/标题、生成器、批次）与 `evidence` 完整写入 `data/batches/batch-*.json`、`data/regression/regression.json`；隔离记录 JSONL 同样携带；审计事件追加 `data/history/events.jsonl` |

## 快速开始

要求 Go 1.24+（本机已用 `/home/hj/go124/go/bin/go` = go1.24.4 验证；默认 `go` 1.27 亦可构建）。

```bash
# 一键端到端演示（构建+测试+全流程，产物写入 ./data，服务在 127.0.0.1:18091）
GO=/home/hj/go124/go/bin/go bash scripts/demo.sh   # 或 make demo

# 分步使用
make build
./bin/kbtestgen catalog                                  # 查看本地 mock 目录
./bin/kbtestgen generate --name 首批基线                  # 全量生成批次
./bin/kbtestgen batches                                  # 列出批次
./bin/kbtestgen serve --addr 127.0.0.1:8080             # 启动服务与审核页

# 新增资料 → 只补相关测试 → 人工审批
./bin/kbtestgen import-material mock/incoming/onboarding-v2.json
./bin/kbtestgen generate --material DOC-ONB-002 --name 接入2.0相关
./bin/kbtestgen review <batch-id> S-001 --decision approve --reviewer 张三
```

打开 <http://127.0.0.1:8080/>：
- `/` 批次列表 + 新建批次表单（主题/资料/类型过滤）。
- `/batches/<batch-id>` 按批次审核页：统计卡、范围标签、每条样本的问题/维度徽章/期望证据引文/来源指针/隔离原因/审核表单。
- `/regression` 人工批准回归集；`/quarantine` 隔离区；`/api/...` JSON 接口。

演示基线批次的确定性结果：16 条种子 → 14 条待审（8 应答 + 6 拒答）+ 2 条隔离
（`S-009` 与 `SEED-A-01` 题干重复；`S-010` 题干泄露答案片段「7 天」）。
导入 `DOC-ONB-002` 后增量批次恰为 2 条（1 应答 + 1 权限拒答）；
再次 `--material` 生成时 2 条全部因与已批准回归集重复而隔离。

## HTTP API 与页面

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 健康检查（Go 版本、`stdlib_only:true`） |
| GET | `/api/catalog` | 当前 mock 目录：角色、主题、文档维度、种子计数与来源文件 |
| GET | `/api/batches` | 批次摘要列表（最新在前） |
| POST | `/api/batches` | 生成批次，body 为 `Scope`：`name/topics/versions/roles/kinds/material_ids` |
| GET | `/api/batches/{id}` | 批次完整结果（样本含 `evidence` 与 `source`） |
| POST | `/api/batches/{id}/review` | 人工审核：`{"sample_id":"S-001","decision":"approve|reject","reviewer":"...","note":"..."}`；隔离样本返回 409 |
| POST | `/api/batches/{id}/approve-all` | 批准批次内全部待审样本 |
| POST | `/api/materials/import-path` | 导入本地资料文件：`{"path":"mock/incoming/onboarding-v2.json"}` |
| POST | `/api/materials` | 直接上传资料 JSON（单文档 / `{documents:[...]}` / 资料包 `{material,seeds}`） |
| GET | `/api/regression` | 人工批准回归集 |
| GET | `/api/quarantine` | 全部隔离记录 |
| GET | `/api/events` | 控制面审计事件 |
| GET | `/` | 批次列表页（含新建批次表单） |
| GET | `/batches/{id}` | **按批次的审核页**（服务端渲染，与批次 JSON 同源） |
| POST | `/batches/generate` | 页面表单生成批次，303 跳转审核页 |
| POST | `/batches/{id}/samples/{sid}/review` | 页面单条批准/驳回表单，303 回审核页并带提示 |
| POST | `/batches/{id}/approve-all` | 页面一键批准表单 |
| GET | `/regression` · `/quarantine` | 回归集页与隔离区页 |

示例：

```bash
curl -s localhost:8080/api/batches | jq '.batches[0].id'
curl -s -X POST localhost:8080/api/batches -H 'Content-Type: application/json' \
  -d '{"topics":["security"]}' | jq '{id,counts}'
curl -s -X POST localhost:8080/api/batches/<id>/review -H 'Content-Type: application/json' \
  -d '{"sample_id":"S-003","decision":"approve","reviewer":"评审人"}'
```

## 留存文件（`--data`，默认 `data/`）

- `data/batches/batch-<batch-id>.json`：批次结果。每个样本含
  `question/kind/topic/principal_role/permission/doc_id/doc_version/refuse_reason/
  evidence(期望证据)/source(样本来源)/fingerprint/status/quarantine/review`。
- `data/regression/regression.json`：仅含人工批准样本，按题干指纹 upsert；改判驳回即移除。
- `data/quarantine/quarantine.jsonl`：每条隔离样本一行（原因、细节、重复指向、来源、证据），只追加。
- `data/history/events.jsonl`：`batch_created` / `material_imported` / `review_decision`
  审计事件，序号单调递增，只追加。
- `data/materials/<doc-id>.json`：导入的新增资料原始 JSON（文档或资料包）。
- `data/mock-seeds/<doc-id>.seeds.json`：资料包附带的关联 mock 种子覆盖。

删除 `data/` 后重新 `generate`/`import-material` 或运行 `scripts/demo.sh` 即可重建演示数据；
Go 测试全部使用 `t.TempDir()`，不写仓库 `data/`。

## 判定规则

- **范围匹配**：`topics/versions/roles/kinds/material_ids` 为可选过滤；指定 `material_ids`
  时只保留 `material_id` 命中的种子（新增资料的“只补相关测试”）。版本维度取目标文档版本，
  版本类拒答种子取其请求版本。
- **重复**：题干经 `NormalizeQuestion`（小写、去空白与标点、仅保留字母数字）后取 SHA-256
  指纹；同批首个样本之后的同指纹样本判 `duplicate`，并与历史批次非隔离样本、回归集比对，
  跨批重复同样隔离且记录 `duplicate_of`。
- **答案泄露**：应答题的 `answer_spans` 归一化后（≥2 个 rune）若为题干归一化子串，
  判 `answer_leak` 并给出命中片段。故意构造的 `SEED-BAD-LEAK-01`（题干含「7 天」）即命中。
- **权限一致性**：应答题角色必须具备文档密级访问权；`permission_denied` 拒答题角色必须
  确实无权访问；矛盾种子以 `invalid_seed` 隔离，不进入待审。
- 批次与回归集写入采用同目录临时文件 + `rename` 原子替换；服务内写操作由互斥槽串行化。

## 代码结构

```
main.go                          CLI 分发（serve/generate/import-material/batches/batch/review/regression/quarantine/catalog）+ go:embed mock 兜底
main_test.go                     CLI 参数穿插解析测试
go.mod                           module kbtestgen，go 1.24，零第三方依赖
mock/roles.json                  角色 × 密级访问矩阵
mock/catalog.json                主题目录与已撤回版本
mock/documents.json              5 篇基础文档（主题/版本/权限/证据段落）
mock/seeds.json                  8 条标准应答题 + 重复/泄露 2 条故意坏种子
mock/seeds-refusal.json          6 条拒答题（权限/版本/主题三类）
mock/incoming/onboarding-v2.json 新增资料样例包（DOC-ONB-002 + 2 条专属种子）
internal/model                   领域类型与常量（样本/证据/来源/批次/回归/事件）
internal/mockdata                mock 加载、资料包解析、目录索引与引用完整性校验
internal/generate                范围匹配、证据装配、归一化/指纹/泄露/重复判定
internal/store                   JSON 原子写、JSONL 只追加、资料与种子覆盖留存
internal/service                 控制编排：生成、审核闸门、回归集 upsert、资料导入、跨批索引
internal/web                     net/http 路由、JSON API、html/template 审核页与静态资源
internal/**/*_test.go            引擎/数据/存储/服务/HTTP 测试（含端到端生命周期）
scripts/demo.sh                  一键端到端演示（go1.24 已实际跑通）
Makefile                         build/test/race/vet/fmt/serve/demo
```

## 测试与校验

```bash
make test          # go test -count=1 ./...
make race          # go test -race -count=1 ./...
make vet && make fmt
# 指定 Go 1.24 工具链：
GO=/home/hj/go124/go/bin/go make test
```

已实际验证（Go 1.24.4 linux/amd64）：`go build ./...`、`go vet ./...`、
`gofmt -l .` 无输出、`go test -race ./...` 全部通过；默认 Go 1.27.4 下测试同样全部通过。
`scripts/demo.sh` 全流程跑通：首批 16 条（隔离 2）→ 批准 10 条入回归 → 隔离审核 409 →
导入新资料 → 增量 2 条并批准（回归集 12 条）→ 重复再生成 2 条隔离 →
`data/` 下批次/回归/隔离/事件 JSON 与 JSONL 齐全，审核页与各 API 均返回 200/303/404/409 预期状态。
