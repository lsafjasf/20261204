# 长对话预算阈值摘要压缩（longconv）

面向“长对话达到预算阈值即触发摘要压缩”的 Go 参考实现。压缩时强制保留
**未完成目标、mock 判定保留的硬约束、近期工具结果与用户锁定消息**；压缩前后
差异可见、锁定消息不删除；新消息到达后只做增量摘要重算；差异页可生成；
差异、锁定消息、摘要版本全部落盘为 JSON。

**技术约束**：`go.mod` 声明 `go 1.24`，零第三方依赖（`go list -m all` 只有
本模块），全部能力仅用 Go 1.24 标准库实现（`unicode/utf8` 预算计量、自实现
LCS 行 diff、`html/template` 差异页、`encoding/json` + 原子 rename 存储、
`net/http` 预览）。

## 需求与实现对照

| 需求 | 实现位置 | 验证 |
| --- | --- | --- |
| 预算阈值触发压缩 | `internal/conv/budget.go`、`compress.go` (`Budget.ShouldCompress`) | `TestBudgetThreshold`、`TestCompressTriggersAtBudgetThreshold` |
| 保留未完成目标 | `mock/goals.json` + `ActiveGoals`，压缩上下文“未完成目标”段 | `TestMockRetentionAndCandidatesApplied` |
| 保留硬约束（mock 决定） | `mock/retention.json` → `MockSource.LoadRetention`，只渲染 `retained=true`，全部评估留审计 | 同上（HC-01/02/03 保留，HC-04/05 不渲染） |
| 保留近期工具结果 | `recentToolResults` 默认最近 3 条 tool 消息 | 断言保留 `m13,m18,m23` |
| 摘要候选来自本地 mock | `mock/candidates.json` → `SelectCandidate`（score 降序、ID 升序），选中 `SUM-C2` | `TestMockRetentionAndCandidatesApplied` |
| 前后差异可见 | `diff.go` LCS 操作序列 + unified 文本 + 统计；`pagetemplate.go` 红绿差异页 | `diff_test.go`、`TestStoreJSONRoundTripAndPage` |
| 用户锁定消息不得删除 | `Message.Locked` 强制保留 + 渲染后内容校验，失败即报错；`locked_messages.json` | `TestLockedMessagesNeverDeleted`、CLI e2e |
| 新消息只增量重算摘要 | `incremental.go` `IncrementalUpdate`：仅处理游标后新消息，delta 合并入 v1，版本 v2 `scope=delta` | `TestIncrementalUpdateOnlyProcessesNewMessages` |
| 前后差异页可生成 | `longconv page` / `demo` / `serve`，产物 `output/diff.html`（自包含） | `TestRunDemoEndToEnd`、HTTP 冒烟 |
| 差异/锁定/摘要版本存 JSON | `store.go` 原子写 `compression_diffs.json`、`locked_messages.json`、`summary_versions.json` | `TestStoreJSONRoundTripAndPage` |

## 快速开始

```bash
# 运行全部测试（Go 1.24+，本机验证环境为 go1.27.4）
go test ./...
go vet ./...

# 一条命令跑通端到端场景并生成全部产物
go run .            # 根入口等价于 demo（也可 go run ./cmd/longconv demo）
go run . demo -show-diff   # 额外在终端打印统一 diff

# 仅执行一次压缩 / 仅重新生成差异页 / 启动网页预览
go run ./cmd/longconv compress
go run ./cmd/longconv page
go run ./cmd/longconv serve -addr 127.0.0.1:8080 -out output
```

默认读取 `./mock`、写入 `./output`，可用 `-mock`、`-out` 覆盖。无参数运行
`go run .` 或 `go run ./cmd/longconv` 等价于 `demo`；`demo`/`compress` 支持
`-show-diff` 在终端输出统一 diff。

## 目录结构

- `main.go`：仓库根入口（`go run .` / `go build .`），薄封装调用 `internal/cli`。
- `cmd/longconv/main.go`：传统命令位置的同名薄入口。
- `internal/cli/`：CLI 子命令（`demo` / `compress` / `page` / `serve`）与端到端测试。
- `internal/conv/model.go`：消息、目标、硬约束、候选、摘要版本、压缩记录、diff 等类型。
- `internal/conv/budget.go`：确定性 token 估算器（CJK 单字、拉丁数字连续段计词元、标点计数）与阈值预算。
- `internal/conv/mock.go`：本地 mock 加载与候选确定性选择。
- `internal/conv/render.go`：压缩前全文快照与压缩后结构化上下文渲染。
- `internal/conv/diff.go`：LCS 行级差分、统一 diff、统计。
- `internal/conv/compress.go`：压缩选择器（锁定/目标/约束/工具/摘要/尾部）与守卫。
- `internal/conv/incremental.go`：基于版本游标的增量摘要合并。
- `internal/conv/store.go`：三类 JSON 的原子读写。
- `internal/conv/page.go` / `pagetemplate.go`：自包含 HTML 差异页。
- `internal/conv/manager.go`：端到端编排与 HTTP 预览。
- `mock/`：`messages.json`（23 条长对话，含锁定消息 m01）、`goals.json`、
  `retention.json`（5 条硬约束及保留决定）、`candidates.json`（3 个候选）、
  `new_messages.json`（压缩后到达的 m24–m26）。
- `output/`：运行 demo 后生成的 JSON 产物与 `diff.html`（已随仓库工作区提供一份示例）。

## 演示场景流程

1. 加载 mock：对话内容估算 1655 token，预算 `limit=1800`、`ratio=0.8`，阈值 1440，
   达到阈值触发 `budget_threshold` 压缩。
2. 模拟用户在压缩前额外锁定旧消息 `m06`；锁定集合 `[m01, m06]` 全部原样进入压缩上下文。
3. 按 mock 决定保留 `HC-01/02/03`，丢弃 `HC-04/05`；选中最高分候选 `SUM-C2` 生成摘要 v1；
   保留最近 3 条工具结果 `m13/m18/m23` 与预算允许的最近对话尾部。
4. 计算行级 LCS 差异（示例：删除 33 行、新增 23 行、一致 17 行），写
   `compression_diffs.json` 并渲染 `diff.html`。
5. 追加 `m24–m26` 三条新消息：增量摘要器只处理这 3 条（170 token），把 delta
   合并进 v1 全文，产出 `summary_versions.json` 中的 v2（`incremental=true`、
   `recomputed_scope=delta`、`base_version=1`），随后重新生成差异页。

## 产物说明

- `output/compression_diffs.json`：`records[]` 含预算、压缩前后渲染全文、
  保留/删除/锁定消息 ID、目标与约束评估、工具结果、摘要版本、`diff.ops`、
  `diff.unified` 与 `diff.stats`。
- `output/locked_messages.json`：每条锁定消息的完整内容、锁定时间与来源
  （`mock-fixture` / `user-demo-lock`）。
- `output/summary_versions.json`：`versions[]` 为不可变版本链，v1 为 mock 候选全量摘要，
  v2 为增量合并摘要，含基线版本、新增消息 ID、覆盖游标与仅重算 token 数。
- `output/diff.html`：顶部指标卡片（前后 token、压缩率、预算、计数）、锁定消息表、
  摘要版本全文、硬约束保留表、消息去向 chips 与红/绿/灰行级 diff，纯内联样式无外部请求。

## 测试

```bash
go test ./... -count=1
```

覆盖：token 估算与阈值、LCS 差分、mock 夹具驱动的压缩（锁定/约束/候选/目标/工具窗口）、
阈值未达与强制压缩、增量摘要只处理新消息且保留 v1 全文、JSON 原子往返、HTML 关键内容与
自包含性、CLI `demo`/`compress`/`page` 端到端与未知命令退出码。

## 备注

- token 估算器是确定性的预算仪表，并非完整分词器；CJK 按字、拉丁/数字连续段按词元。
- 压缩只生成“压缩上下文视图”，原始消息始终保留在内存转录与压缩记录的
  `before_rendered` 中；锁定消息在任何选择/裁剪路径下都有强制保留与校验守卫。

Repository initialized for 20261204.
