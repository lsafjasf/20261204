# ctxaudit — 模型调用上下文块审计

纯 Go 1.24 标准库实现（无第三方依赖）。每次模型调用时记录每个上下文块的
来源、优先级、Token 数和版本，并以不可变快照 + 链式哈希保证历史不被静默改写。

## 需求映射

- **每次调用记录块元数据**：来源、优先级、Token 数、版本写入快照记录
  （`internal/snapshot`，结构见 `internal/domain` 的 `BlockRecord`）。
- **仅用 Go 1.24 标准库**：Token 估算用 `unicode`/`bufio`/`strings`
  （`internal/token`），哈希用 `crypto/sha256`，JSON 用 `encoding/json`。
- **块抽取与压缩候选来自本地 mock**：`testdata/mock_extractions.json`、
  `testdata/mock_compressions.json`，由 `internal/mockstore` 读取。
- **压缩/替换后生成新快照**：先存抽取快照，应用压缩/替换动作（版本号 +1）
  后再存一份快照，旧快照永不修改。
- **敏感来源只显示脱敏标识**：标签为 `masked:<kind>:<sha256前8位>`，
  原始引用不出现在任何快照或结果中（`internal/mask`）。
- **历史不能被静默改写**：快照 ID 对全部字段做 SHA-256，快照之间以
  `prev_id` 链式链接；归档为 JSONL 追加写，JSON 产物用
  `O_CREATE|O_EXCL` 拒绝覆盖，`verify` 可检测任何字段篡改。
- **发送顺序页由结果提供**：调用结果 JSON 内嵌 `send_order_page`
  （按优先级降序、同优先级保持原顺序），消费方无需自行排序（`internal/order`）。
- **块差异可逐项回溯**：两份快照逐块、逐字段对比
  （`internal/diff`，输出 `snapshot_diff_*.json`）。
- **脱敏来源与快照归档到 JSON 文件**：产物位于 `artifacts/`。

## 目录结构

```
cmd/ctxaudit/            CLI 入口（run / verify / order / list）
internal/domain/         领域类型与 JSON 结构
internal/token/          标准库 Token 估算
internal/mask/           敏感来源脱敏
internal/snapshot/       不可变快照、链式哈希、JSONL 归档
internal/diff/           快照逐项差异
internal/order/          最终发送顺序页
internal/mockstore/      本地 mock JSON 读取
internal/archive/        排他写 JSON 归档
internal/pipeline/       端到端流水线
testdata/                mock 抽取与压缩候选
artifacts/               运行产物（快照、脱敏注册、差异、调用结果）
```

## 使用

```bash
go test ./...                                   # 全部单元/端到端测试
go run ./cmd/ctxaudit run                       # 跑一次完整流水线
go run ./cmd/ctxaudit list                      # 列出归档快照
go run ./cmd/ctxaudit verify                    # 校验快照链未被篡改
go run ./cmd/ctxaudit order -result artifacts/runs/call_result_call-20261204-001.json
```

运行后产物：

- `artifacts/snapshots/snapshots.jsonl`：追加式不可变快照链
- `artifacts/runs/masked_sources_<callID>.json`：脱敏来源注册表
- `artifacts/runs/snapshot_diff_<callID>.json`：逐块逐字段差异
- `artifacts/runs/call_result_<callID>.json`：调用结果（含发送顺序页）

重复执行 `run` 会因文件已存在而失败，避免归档被覆盖；如需新一轮调用，
更换 `-out` / `-snapshots` 目录或调用 ID。
