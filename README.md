# docchunker

文档切分与边界完整性校验系统（Go 1.24，仅用标准库）。切分后校验**句子、表格行、代码块、脚注**
四类边界；跨块证据候选由**本地 mock** 模拟；支持保留原文坐标的边界修正、按块重放、受影响块
重切，以及人工确认边界的防覆盖保护。切分检查页是一个纯静态页面，**全部数据通过接口读取**。

## 功能对照

| 需求 | 实现 |
| --- | --- |
| 句子 / 表格行 / 代码块 / 脚注边界校验 | `internal/docchunker/verifier.go`（终止符、表格行列、围栏配对、脚注标记、坐标与文本一致性） |
| 仅用 Go 1.24 标准库 | `go.mod` 声明 `go 1.24`，无第三方依赖 |
| 跨块证据本地 mock | `internal/evidence/evidence.go` 的 `MockProvider`，保留前后句文本与原文坐标 |
| 重新切分只替换受影响块 | `internal/service/resegment.go` 的 `Resegment(from,to)` |
| 人工确认边界不被覆盖 | `boundaries.json` + 重切时 `enforceConfirmed` 在确认点强制切块，修正接口返回 409 |
| 修正保留原坐标、按块重放 | `corrections.json` 记录 `oldBoundary/newBoundary`；`Replay(blockID)` |
| 块坐标与人工边界写入 JSON | `blocks.json` / `boundaries.json` / `corrections.json` / `evidence.json` |
| 检查页通过接口读取 | `internal/httpapi` + `webassets/`（`fetch('/api/*')`，无服务端渲染） |

## 目录结构

```
cmd/docchunker/            CLI：chunk / verify / serve
internal/docchunker/       切分、句子拆分、坐标模型、边界校验器
internal/evidence/         跨块证据 Provider 接口与本地 mock
internal/store/            JSON 持久化（原子写）与状态模型
internal/service/          修正、确认、受影响块重切、按块重放
internal/httpapi/          JSON HTTP 接口 + go:embed 静态检查页
testdata/sample.md         含四类边界的样例文档
```

## 快速开始

```bash
# 切分并落盘 JSON（默认目录 .data/project）
go run ./cmd/docchunker chunk -input testdata/sample.md -dir .data/demo

# 只输出校验报告
go run ./cmd/docchunker verify -input testdata/sample.md

# 启动检查页与接口
go run ./cmd/docchunker serve -addr :8080 -dir .data/demo
# 浏览器打开 http://localhost:8080/
```

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/state` | 完整项目状态 |
| GET | `/api/blocks` / `/api/blocks/{id}` | 块列表 / 单块（含坐标） |
| GET | `/api/evidence` | mock 跨块证据（前后句 + 坐标） |
| GET | `/api/report` | 边界校验报告 |
| POST | `/api/source` | 上传源文档并切分 `{name,text}` |
| POST | `/api/blocks/{id}/confirm?edge=start|end` | 人工确认边界 |
| POST | `/api/blocks/{id}/correct` | 修正边界 `{newStart,newEnd,reason}`，确认过的返回 409 |
| POST | `/api/resegment` | 区域重切 `{from,to}`，仅替换受影响块 |
| POST | `/api/replay` | 重放修正 `{blockId}`，留空重放全部 |

## 坐标与修正模型

- 每个块保存 `span.start/end`（字节偏移 + 1 起的行列号）与逐行 `lines` 坐标，切分时一次性捕获。
- 修正只改块的当前坐标，原始坐标保存在 `corrections.json` 的 `oldBoundary`，不会被改写。
- 人工确认的偏移量写入 `boundaries.json`；重切时任何会跨过该偏移的新块都会在该点被强制切开。

## 测试

```bash
go test ./...
go vet ./...
gofmt -l .
```
