# factcheck — 事实核查 CLI

纯 Go 1.24 标准库实现（无第三方依赖）的答案事实核查工具：把答案中的每条事实主张对齐到具体引用片段，给出支持等级，支持引用增量更新、人工确认锁定，并生成可回放的自包含核查页。

## 需求与实现对照

| 需求 | 实现 |
| --- | --- |
| 每条事实主张对齐到具体引用片段，并标记支持/部分支持/反驳/未覆盖 | `internal/ingest` 词项重叠对齐；`internal/judge` 四档判定，等级枚举见 `internal/model/model.go` |
| 主张与引用依托 Go 1.24 标准库 | `go.mod` 声明 `go 1.24`；仅 import 标准库；示例主题即 Go 1.24 标准库（`crypto/sha3`、`os.Root`） |
| 部分支持/反驳由本地 mock 给出 | `internal/judge` 的 `MockJudge` + 规则文件（默认规则内置，可用 `-rules` 覆盖） |
| 引用更新后只重开受影响主张 | SHA3-256 指纹（主张文本+对齐片段内容）变化才重开，见 `internal/pipeline/update.go` |
| 人工确认判断不能被模型重跑覆盖 | `HumanConfirmed` 锁定；更新只标 `stale`，`rejudge` 直接跳过 |
| 核查页可回放展示 | `internal/render` 生成自包含 HTML，事件快照内嵌，页面内可单步/自动回放 |
| 记录人工确认时间 | `Claim.ConfirmedAt`（UTC RFC3339） |
| 支持等级与确认时间交给 JSON 维护 | 工作区 `state.json` 是唯一事实来源，原子写入 |

## 工作区文件

```
state.json      # 全部主张、支持等级、人工确认时间、指纹、stale 标记
citations.json  # 当前引用片段集
events.log      # 仅追加事件日志（每条含主张快照），回放的数据基础
review.html     # 渲染出的自包含核查页
```

## 快速开始

```bash
./scripts/demo.sh
```

或手动执行：

```bash
go build -o factcheck ./cmd/factcheck

factcheck ingest  -workspace ./ws -answer testdata/example/answer.md \
                  -citations testdata/example/citations.v1.json
factcheck confirm -workspace ./ws -claim C2 -verdict refuted
factcheck update-citations -workspace ./ws -citations testdata/example/citations.v2.json
factcheck rejudge -workspace ./ws
factcheck replay  -workspace ./ws
factcheck render  -workspace ./ws -o review.html
factcheck serve   -workspace ./ws -addr :8080
```

## 答案与引用格式

答案是普通 Markdown，事实主张用方括号标记，ID 与正文用冒号分隔：

```
[[C1: Go 1.24 标准库新增了 crypto/sha3 包。]]
```

引用片段是 JSON 数组，每条含 `id`、`source`、`text`、`version`，见 `testdata/example/citations.v1.json`。

## 判定与重开规则

- 对齐：对主张与片段分词（拉丁词 + 中文相邻二元组），按命中词数选最相关片段；命中精度低于 30% 视为未覆盖。
- 未覆盖：没有任何对齐片段时短路判定为“未覆盖”，不进入规则表。
- mock 规则：`claimKeywords` 必须出现在主张中、`keywords` 必须出现在片段证据中，两组条件同时满足才触发“部分支持/反驳”，避免片段里的否定词误伤无关主张；都不命中则为“支持”。
- 指纹：`SHA3-256(主张文本 + 对齐片段 ID 与文本)`，片段内容变化即改变指纹。
- 引用更新：指纹变化的未锁定主张重新对齐并判定；人工确认的主张保留原等级，只置 `stale=true` 并在事件中记录“建议对齐”。
- 回放：`events.log` 中每个事件都带当时的主张快照，页面 JS 按序应用快照重建等级演变；`replay` 子命令在服务端重建并与 `state.json` 对照。

## Go 1.24 标准库使用点

- `crypto/sha3`（Go 1.24 新增）：主张/片段指纹。
- `os.Root`（Go 1.24 新增）：把状态文件访问限制在工作目录内，路径逃逸直接报错（见 `internal/store` 与其测试）。
- `embed`：HTML 模板编译进二进制，核查页生成不依赖外部资源。
- `html/template`、`encoding/json`、`net/http`、`regexp` 等标准库完成渲染、序列化、预览与解析。

## 测试

```bash
go test -cover ./...
go vet ./...
```

覆盖分词对齐、指纹变化、mock 四档判定、人工锁定、增量重开、事件回放与 `os.Root` 逃逸防护。
