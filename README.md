# 知识引用许可审计台（license-audit）

面向「知识引用」场景的许可证合规审计系统：登记每个来源的**允许用途、地区限制、有效期**，对引用任务做三维判定；发生许可冲突时，通过**本地 mock 接口**获取可替换来源建议并由同一引擎复核，或给出**明确的不可使用原因**；许可证页一律经 HTTP 接口读取；支持审计导出，冲突来源与导出记录都落盘为 JSON，并长期保留**状态、处理状态与历史快照**。

模块 `github.com/lsafjasf/20261204/licenseaudit`，`go 1.24`，**仅使用 Go 标准库**（`net/http`、`encoding/json`、`encoding/csv`、`time`、`crypto/sha256`、`embed`、`text/tabwriter` 等），无第三方依赖。

## 需求映射

| 需求 | 实现位置 |
| --- | --- |
| 记录来源的允许用途 / 地区限制 / 有效期 | `internal/model/license.go` 的 `License{AllowedUses, AllowedRegions, DeniedRegions, ValidFrom, ValidTo, ValidityTZ}`；种子数据 `internal/seed/scenario.go` |
| 用途、地区、有效期由 Go 1.24 标准库承载 | 用途为类型化枚举集合（`model.Use` + `map` 判定）；地区为码表 + `model.RegionMatches`（含 GLOBAL 通配与 EU/EEA  bloc）；有效期用 `time.ParseInLocation` / `time.LoadLocation` 按许可方 IANA 时区计算半开窗口（`internal/license/engine.go`） |
| 可替换来源建议交给本地 mock 响应 | `internal/mock/mock.go`：mock HTTP 服务 `POST /v1/license/suggest-replacements` 与客户端；夹具 `data/mock/license_mock.json`（目录 + 规则），编排见 `internal/audit/service.go` 的 `enrichSuggestions` |
| 许可证页通过接口读取 | mock `GET /v1/license-pages/{sourceID}`（正文 + sha256 + 摘要）；审计时经 `LicensePageReader` HTTP 接口拉取并留痕；对外暴露 `GET /api/sources/{id}/license-page` |
| 冲突时提供可替换来源或明确不可使用原因 | 候选经 `license.Evaluate` 复核，合格者可一键/批量采用；无合格候选或 mock 返回空时写入 `NoReplacementReason`，处理动作 `replace` / `mark_unusable` / `close`（`internal/audit/resolve.go`） |
| 支持审计导出 | CLI `license-audit export --format json|csv`；HTTP `POST /api/exports`、`GET /api/exports/{id}/download`；渲染见 `internal/audit/export.go` |
| 冲突来源与导出记录到 JSON，保留状态、处理状态与历史快照 | `data/audit/conflicts.json`、`data/audit/exports.json`；每条记录含 `status`、`processing_status` 与追加式 `history[].snapshot`；原子写见 `internal/store/store.go` |

## 快速开始

```bash
# 一键复现完整演示（重建二进制、清空 data/、seed → audit → resolve --all → export）
make demo

# 或分步执行
make build
make seed                 # 生成 data/registry/knowledge.json 与 data/mock/license_mock.json
make audit                # 固定审计时点 2026-12-04T02:00:00Z（可用 AUDIT_AT 覆盖）
make resolve              # 批量处理：4 条采用替换，2 条判定不可用
make export-json          # 导出 JSON 报告并写导出台账
make export-csv            # 导出 CSV（每条引用一行）
make serve                # 启动网页控制台 http://127.0.0.1:8090/
make test                 # 运行全部单元/端到端测试（含 -race 可另跑 go test -race ./...）
make vet fmt
```

也可直接使用二进制：

```bash
./bin/license-audit seed --root data
./bin/license-audit audit --root data --at 2026-12-04T02:00:00Z
./bin/license-audit resolve --all --root data
./bin/license-audit export --root data --format json --at 2026-12-04T02:00:00Z
./bin/license-audit serve --addr 127.0.0.1:8090 --root data
# 单独启动 mock 许可门户，再用 --mock-url 对接：
./bin/license-audit mock serve --addr 127.0.0.1:8091 --root data
./bin/license-audit audit --root data --mock-url http://127.0.0.1:8091
```

未带 `--at` 时使用当前 UTC 时间；`audit`/`export`/`serve` 在缺少种子数据时会自动生成。

## 演示场景（审计时点 2026-12-04）

8 条引用覆盖全部判定分支，`make demo` 后的最终台账状态如下：

| 引用 | 来源（许可） | 冲突维度 | mock 替换建议 | 处理结果 |
| --- | --- | --- | --- | --- |
| CIT-01 | Go 1.24 标准库文档（BSD-3，全球，长期） | 无（需署名提醒） | — | 合规 |
| CIT-02 | 开放配图集（CC BY 4.0，全球） | 无（需署名提醒） | — | 合规 |
| CIT-03 | 华衡付费白皮书（仅研究/内部、仅 CN、2025-11-30 到期） | 已过期 + 用途越界（商业/公开发布） | `alt-open-industry-report`（CC BY 4.0，合格） | `resolved` → 采用替换 |
| CIT-04 | 欧盟数据集（EU/EEA，2026 年底到期） | 地区限制（CN） | `alt-global-open-dataset`（CC0，合格） | `resolved` → 采用替换 |
| CIT-05 | 学术预印本（CC BY-NC-ND） | 用途越界（商业 + 修改） | `alt-paper-ccby`（合格）；`alt-paper-nc-sa`（复核不通过） | `resolved` → 采用 CC BY 作者版 |
| CIT-06 | 2019 旧 Wiki 归档（CC BY-SA，2024 年底到期） | 已过期 | `alt-legacy-mirror-expired`（候选本身也已于 2024-06 到期，复核不通过） | `blocked` → 明确不可使用原因 |
| CIT-07 | 2027 预览文档（2027-01-01 生效） | 尚未生效 | `alt-current-stdlib-docs`（Go 1.24 稳定版 BSD，合格） | `resolved` → 采用当前稳定文档 |
| CIT-08 | 受限金融数据库（明确禁止 CN/RU） | 地区禁运（CN） | mock 返回空 + 禁运原因 | `blocked` → 明确不可使用原因 |

## 数据与 JSON 留痕

```
data/
├── registry/knowledge.json      # 来源 + 许可证三维条款 + 引用任务（resolve 后回写替换来源）
├── mock/license_mock.json       # mock 夹具：14 个许可证页、6 个替换候选、6 条建议规则
├── audit/
│   ├── conflicts.json           # 冲突台账（核心交付）
│   └── exports.json             # 导出台账（核心交付）
├── reports/RUN-*.json           # 每次审计的时点完整报告
└── exports/license-audit-EXP-*.json|csv
```

`conflicts.json` 中每条 `conflicts[]` 记录同时保留：

- `status`：审计状态 `conflict | resolved | blocked | closed`（中文标签见 `model.ConflictStatusLabel`）；
- `processing_status`：处理状态 `pending | mock_suggested | replacement_applied | unusable | closed`；
- `violations[]`：维度、中文说明、期望/实际值；`candidates[]`：mock 候选及其引擎复核结果；
- `decision`：动作、采用的候选、原因、决策人、时间；
- `history[]`：追加式流转记录，每条含 `from/to` 状态与完整 `snapshot`（候选数、合格数、决策、时间）。

`exports.json` 中每条 `exports[]` 记录保留 `status`（`pending|completed|failed`）、`processing_status`（`requested|rendering|written|failed`）、产物文件名、sha256、字节数、计数与 `history[].snapshot`。所有 JSON 写入均为「临时文件 + fsync + 原子 rename」。

## HTTP API（`make serve`，默认 `127.0.0.1:8090`）

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/healthz` | 健康检查与当前 mock 地址 |
| `GET /api/meta` | 用途/冲突维度/状态枚举的中文标签 |
| `GET /api/registry` | 来源许可与引用任务 |
| `GET /api/sources/{id}` | 单个来源 |
| `GET /api/sources/{id}/license-page` | **经接口读取** mock 许可证页（正文/摘要/sha256/读取时间） |
| `POST /api/audit/run` | 执行审计，body 可选 `{"at":"2026-12-04T02:00:00Z"}` |
| `GET /api/reports/latest` | 最近一次内存中的审计报告 |
| `GET /api/conflicts` | 冲突台账（含历史快照） |
| `POST /api/conflicts/{id}/resolve` | 处理单条：`{"action":"replace","candidate_id":"alt-..."}` 或 `{"action":"mark_unusable","reason":"..."}` / `{"action":"close"}` |
| `POST /api/conflicts/resolve-all` | 批量自动处理 |
| `GET /api/exports` | 导出台账 |
| `POST /api/exports` | 运行审计并导出：`{"format":"json|csv","at":"..."}`，返回导出记录 |
| `GET /api/exports/{id}/download` | 下载导出产物（`Content-Disposition` 附件） |
| `GET /` | 内嵌中文网页控制台（引用许可表、冲突处理与历史时间线、导出记录与下载、许可证页弹窗） |

mock 服务自身的接口：`GET /healthz`、`GET /v1/license-pages/{sourceID}`、`POST /v1/license/suggest-replacements`、`GET /v1/fixture`。

## 代码结构

- `internal/model`：领域类型、状态枚举、快照/台账/报告结构与地区/用途匹配助手；
- `internal/license`：三维许可判定引擎（含时区边界）与候选复核；
- `internal/mock`：本地 mock HTTP 服务、夹具加载与 HTTP 客户端（可进程内 `httptest` 或独立 `http.Server`）；
- `internal/seed`：确定性场景数据与许可证页正文生成；
- `internal/store`：JSON 工作区、原子写、台账/报告/产物读写；
- `internal/audit`：审计编排、冲突 upsert 幂等、mock  enrich、人工/批量处理、导出渲染与台账历史；
- `internal/httpapi`：JSON API 与内嵌控制台；
- `cmd/license-audit`：CLI 子命令 `seed / audit / resolve / export / serve / mock serve / version` 与 `cmd/license-audit/web/index.html`；
- `scripts/demo.sh`：可复现演示流水线。

测试覆盖引擎边界（时区跨日、未生效、地区 bloc、用途缺失）、mock HTTP 往返与规则、JSON 台账快照持久化、审计端到端（6 冲突分支、幂等、4 替换/2 不可用、校验失败、JSON/CSV 导出）以及 HTTP API + 控制台，`go test ./...` 与 `go test -race ./...` 均通过。

## 设计说明

- **mock 边界是真实 HTTP**：审计服务依赖 `LicensePageReader` / `ReplacementSuggester` 两个小接口，生产装配用 `mock.Client` 走 `net/http`；`audit`/`serve` 默认在进程内启动夹具服务，也可用 `--mock-url` 对接 `license-audit mock serve` 的独立进程。
- **建议与裁决分离**：mock 只负责「推荐来源」，候选许可证条款回到本地引擎按同一审计时点复核，不合格候选（如过期镜像、NC-SA）会被明确标记并进入不可使用原因，避免盲信 mock。
- **可重复与可审计**：种子时点固定为 2026-12-04；CLI 所有写操作经互斥与原子落盘；每次状态流转都追加快照，台账文件本身即是审计证据。
