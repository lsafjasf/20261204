# NormGate

多供应商 LLM 响应的字段归一化网关，纯 Go 1.24 标准库实现（无第三方依赖）。

## 能力

- 三家供应商适配器：OpenAI、Anthropic、Gemini，统一归一化**工具调用、引用、错误**字段到 `internal/canonical` 标准模型。
- 归一化分两级：
  - **致命失败**（缺关键字段、信封无法解析）返回错误，负载被拦截。
  - **字段异常**（如工具参数不是合法 JSON、引用类型不支持）记录异常并保留供应商原始旧值，响应标记为降级，同样禁止进入业务层。
- 每次摄入（成功 / 异常 / 失败）都把**原始响应**与**异常字段旧值**追加写入 JSONL 审计文件。
- 业务层 (`internal/business`) 只接受无异常的 `canonical.Response`，不接触任何供应商原始结构。
- 本地 mock (`internal/mock`) 通过 `go:embed` 提供固定兼容样例，模拟供应商 HTTP 响应。
- 固定样例重放 (`internal/replay`)：适配器升级后重放同一批样例并按清单断言，CLI 失败返回非零退出码。
- 适配器页为静态页面，所有数据均通过 HTTP 接口读取，无服务端模板。

## 目录结构

```
cmd/server/             HTTP 服务入口
cmd/replay/             固定样例重放 CLI（适配升级后回归）
internal/canonical/     供应商中立的标准模型（业务层唯一入口类型）
internal/normalize/     三家适配器、异常模型、适配器注册表
internal/samples/       go:embed 固定样例与兼容清单
internal/mock/          本地 mock 供应商 HTTP 处理器
internal/replay/        重放引擎与清单断言
internal/store/         JSONL 审计存储（原始响应 + 异常旧值落盘）
internal/business/      业务层守卫，拒绝任何带异常的响应
internal/pipeline/      归一化 -> 审计 -> 业务层 的流水线
internal/server/        HTTP 接口与适配器静态页 (web/)
```

## 运行

```bash
# 运行全部测试（含固定样例重放回归）
go test ./...

# 适配器升级后的兼容重放；有样例不匹配时退出码为 1
go run ./cmd/replay

# 启动服务（默认 :8080，审计文件默认 data/audit/audit.jsonl）
go run ./cmd/server -addr :8080 -audit-dir data/audit
```

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/adapters` | 已注册适配器及最低适配版本、样例数 |
| GET | `/api/samples` | 内嵌固定兼容样例清单 |
| POST | `/api/ingest` | 提交 `{provider, payload}` 执行归一化流水线；拦截返回 422 |
| GET | `/api/audit` | 全部审计记录（含原始响应、归一结果、异常旧值） |
| GET | `/api/anomalies` | 仅异常 / 失败记录，供页面展示字段归一异常 |
| POST | `/api/replay/run` | 重放固定样例并返回逐条断言结果 |
| GET | `/api/replay/last` | 最近一次重放报告 |
| GET | `/mock/{provider}/{sampleID}` | 本地 mock 供应商响应 |
| GET | `/` | 适配器页（仅通过上述接口取数） |

## 需求映射

| 需求 | 实现位置 |
| --- | --- |
| 工具调用 / 引用 / 错误字段归一化 | `internal/normalize/{openai,anthropic,gemini}.go` |
| 保留原始响应用于审计 | `internal/store`，`Record.Raw` 逐字节保存 |
| 纯 Go 1.24 标准库后端 | `go.mod` 仅声明 `go 1.24`，无外部依赖 |
| 兼容性样例在本地 mock 模拟 | `internal/mock` + `internal/samples`（`go:embed`） |
| 归一化失败禁止进入业务层 | `internal/pipeline` 拦截 + `internal/business` 守卫 |
| 适配器升级后重放固定样例 | `cmd/replay`、`internal/replay`、清单 `manifest.json` |
| 适配器页通过接口读取 | `internal/server/web` 静态页调用 `/api/*` |
| 显示字段归一异常 | `/api/anomalies` 与页面“字段归一异常”表格 |
| 原始响应与异常字段保留旧值落 JSON 文件 | `data/audit/audit.jsonl`（JSONL，每行一条记录） |

## 审计记录示例

每条 JSONL 记录包含：`id`、`at`、`provider`、`status`（ok/anomalous/failed）、
`blocked`、`anomalies[].old_value`（异常字段的供应商原始值）、`raw_response`
（原始负载逐字节保留）、`normalized`（归一化结果，失败时为空）。
