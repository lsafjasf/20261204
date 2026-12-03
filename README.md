# 20261204

Repository initialized for 20261204.

## 流式工具调用参数装配（Go 1.24，仅标准库）

工具调用参数以流式片段到达，系统缓存并拼接为完整结构后才校验执行：

- **断流不执行半成品**：未完结的调用经 `Interrupt` 进入隔离队列，绝不放行执行。
- **重复片段**：按 seq 去重，直接丢弃并计数。
- **乱序片段**：暂存于 `data/reorder.json`，缺口补齐后回放拼接。
- **Schema 不匹配**：拼接完成后由本地 mock Schema 校验，拒绝并记录原因。
- **取消释放**：`Cancel`/`CancelBatch` 释放待执行调用；未完结流同时隔离。
- **隔离队列**：半截调用持久化在 `data/isolation.json`。
- **状态页**：`/status` 按批次分组展示接口记录，附隔离队列。

### 运行

```sh
go run ./cmd/server -addr :8080 -data data
```

### 接口

- `GET /status` 状态页（按批次展示）
- `GET /api/batches` 按批次分组的接口记录 JSON
- `GET /api/isolation` 隔离队列
- `POST /api/mock/{batch}` 回放本地 mock 片段流（含半截调用与 Schema 错误）
- `POST /api/cancel/{call}` 取消并释放单个调用
- `POST /api/cancel-batch/{batch}` 取消并释放整个批次

### 测试

```sh
go test ./...
```
