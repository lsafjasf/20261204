# 检索故障诊断台

一个只使用 Go 1.24 标准库的本地检索故障实验服务。它把检索失败拆成五类，
为每类生成可操作诊断；修复时只重跑受影响阶段，其余成功阶段直接复用。失败证据和
修复前后对照都保存为 JSON，并可通过故障页和 API 回读。

## 功能

- 区分 `unresolved`（未解析）、`no_match`（无匹配）、`permission_denied`
  （权限拒绝）、`index_missing`（索引缺失）、`rerank_error`（重排异常）。
- 每类诊断包含失败阶段、证据检查项、建议动作、受影响阶段和建议来源。
- 五个检索阶段均记录耗时：`parse`、`index_lookup`、`authorize`、`retrieve`、
  `rerank`。耗时值从 `mock/stage_timings.json` 读取。
- 修复建议从 `mock/repair_suggestions.json` 读取；修复表单按 mock 自动修复建议预填。
- 修复后只执行 mock 指定的受影响阶段；未受影响且上次成功的阶段标记为 `reused`。
- 原始失败 attempt 只追加、不修改；保存时还会校验历史 attempt 未被改写或删除。
- 故障页可从持久化 JSON 重新渲染，进程重启后仍能回读历史与对照。
- 每个修复生成 before/after 阶段耗时对照，并保存为 JSON。

全部实现仅依赖标准库，`go.mod` 声明 `go 1.24`。

## 快速启动

```bash
go run ./cmd/searchfault -seed -repair-seeded
```

打开 <http://127.0.0.1:8080>。`-seed` 会为 `mock/demo_scenarios.json` 中的五个
场景各生成一条故障；`-repair-seeded` 会立即按建议修复，便于直接查看前后对照。

只启动服务：

```bash
go run ./cmd/searchfault
```

常用参数：

```text
-addr 127.0.0.1:8080   监听地址
-mock mock              本地 mock 目录
-data data              失败证据和对照 JSON 目录
-seed                   生成五个演示故障
-repair-seeded          生成后立即自动修复
```

重复执行种子命令会新增故障记录。需要全新数据时请指定新的 `-data` 目录。

## 五类故障

| 分类 | 触发示例 | 失败阶段 | 诊断重点 |
| --- | --- | --- | --- |
| 未解析 | `退款 "流程`、空查询、悬空 `AND` | `parse` | 错误位置、闭合/删除引号或运算符的建议 |
| 无匹配 | `量子纠缠 火星基地` | `retrieve` | 解析词项、候选文档数、匹配策略 |
| 权限拒绝 | 身份 `guest` 访问私有 `handbook-v1` | `authorize` | 身份、目标索引、ACL、deny 策略结果 |
| 索引缺失 | 请求 `reports-2025` | `index_lookup` | 请求索引、索引状态、可用索引、默认索引 |
| 重排异常 | `handbook-shadow` 返回 NaN 分数 | `rerank` | 重排模式、候选数、worker 错误 |

权限拒绝诊断只展示身份、索引和 ACL，不展示候选文档内容。公开 API 也会移除内部
`RuntimeState`，避免泄露召回语料。

## 最小重跑

修复规则中的 `affected_stages` 决定重跑范围。请求字段发生变化时会补充必要依赖：

- 查询变化：重跑 `parse`、`retrieve`、`rerank`。
- 索引变化：重跑 `index_lookup`、`authorize`、`retrieve`、`rerank`。
- 身份变化：重跑 `authorize`、`retrieve`、`rerank`。
- 重排模式变化：重跑 `rerank`。

例如重排异常修复只重跑 `rerank`，之前四个阶段保留原耗时并标记 `reused`。每次修复
的 attempt 都记录 `rerun_stages`、`reused_stages`、`rerun_stage_ms` 和
`reused_stage_ms`。

## JSON 持久化

默认写入 `data/`：

```text
data/
  failures/<fault-id>.json      原始失败证据、所有 attempt、诊断、阶段耗时
  comparisons/<fault-id>.json   该故障所有修复的 before/after 对照
```

文件使用临时文件 + `rename` 原子替换。`failures` 文件保存时会比较历史 attempt 的
JSON 字节，禁止截断或改写旧证据，只允许在尾部追加修复 attempt。

主要字段：

- `evidence.attempts[]`：按时间追加的 attempt；第一个通常是原始失败。
- `evidence.status`：`open`、`repaired` 或 `repair_failed`。
- `attempt.stages[]`：每个阶段的状态、mock 耗时、错误/说明、复用来源。
- `comparison.before/after`：修复前后 attempt 的阶段耗时快照。
- `comparison.stage_deltas[]`：逐阶段 before/after 状态、耗时和差值。

## HTTP API

| 方法 | 路径 | 作用 |
| --- | --- | --- |
| `POST` | `/api/searches` | 执行检索；失败时返回 `fault_id` 并保存证据 |
| `GET` | `/api/faults` | 故障列表 |
| `GET` | `/api/faults/{id}` | 回读脱敏后的失败证据 JSON |
| `GET` | `/api/faults/{id}/comparisons` | 回读 before/after 对照 |
| `POST` | `/api/faults/{id}/repairs` | 修复最新失败 attempt |
| `GET` | `/faults/{id}` | 可刷新、可重启回读的故障页 |
| `GET` | `/healthz` | 健康状态与 mock/数据源 |

检索示例：

```bash
curl -sS -X POST http://127.0.0.1:8080/api/searches \
  -H 'Content-Type: application/json' \
  -d '{"query":"退款","index":"handbook-shadow","tenant":"acme","rerank_mode":"auto"}'
```

返回体包含 `fault_id`。使用空对象修复时会应用 mock 自动修复建议：

```bash
curl -sS -X POST http://127.0.0.1:8080/api/faults/<fault-id>/repairs \
  -H 'Content-Type: application/json' \
  -d '{}'
```

也可传入部分覆盖字段：

```json
{
  "query": "退款 流程",
  "index": "handbook-v1",
  "tenant": "acme",
  "rerank_mode": "safe"
}
```

空字符串字段不会覆盖自动修复值。

## Mock 数据

- `mock/indexes.json`：索引、租户 ACL、重排模式、文档语料。
- `mock/stage_timings.json`：五个阶段的本地耗时。
- `mock/repair_suggestions.json`：五类故障的建议动作、受影响阶段、自动修复值。
- `mock/demo_scenarios.json`：五个可直接复现的请求。

修改这些文件后重启服务即可生效，无需重新编译业务代码。

## 测试

```bash
go test ./...
go vet ./...
```

测试覆盖五类分类与诊断来源、解析错误、最小重跑范围、复用耗时、append-only
历史保护、JSON 重启回读、脱敏 API、前后对照和 HTML 故障页。
