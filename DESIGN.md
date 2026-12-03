# 智能体任务取消与恢复

基于 Go 1.24 标准库（`context`、`sync`、`encoding/json`、`net/http`）实现的任务取消传播、
不可逆调用对账、本地检查点恢复与只读状态页。

## 需求映射

- 停止信号传播：`Engine` 用 `context.WithCancelCause` 建立取消上下文，串联外部 parent 上下文，
  一次取消同时传播到排队步骤（`execute` 循环按 `ctx.Done()` 跳过）、并行工具
  （`runParallel` 中每个 goroutine 共享可取消 ctx）和事件订阅（`event.Bus` 关闭订阅通道，
  订阅 ctx 派生自任务运行 ctx）。
- 取消信号由标准库处理：不引入第三方取消框架，全部能力来自 `context`、`sync.Once`、
  `context.AfterFunc`、`context.WithoutCancel`。
- 不可逆调用不能假取消：`executeCall` 对 `Irreversible() == true` 的工具用
  `context.WithoutCancel` 派生上下文执行；取消时不打断调用，等待真实结果，并写入
  `irreversible_calls.json` 与 `reconciliations.json`，对账记录初始为 `pending`。
- 重复取消幂等：`Cancel` 以 `cancelRequested` 标志加 `sync.Once` 保护，重复调用直接返回，
  取消原因以第一次为准。
- 检查点来自本地 mock：`store.LocalMockCheckpoint` 把检查点原子覆盖写到
  `checkpoint.json`，只保留最后一份；`Resume` 只从 `LastCompletedIndex + 1` 继续，
  已完成步骤不重放。
- 取消结果可恢复：`Checkpoint` 内嵌 `Cancel` 与 `CancelHistory`，恢复后仍可读取取消原因、
  跳过步骤、在途不可逆调用和对账 ID。
- 状态页可读取：`Engine.StatusHandler()` 暴露 `GET /status`，返回当前任务状态、
  步骤状态、在途调用、待对账与取消历史的 JSON 快照。
- 记录落 JSON 文件：`store` 包以原子写（临时文件 + rename）维护
  `irreversible_calls.json` 和 `reconciliations.json`。

## 目录结构

- `internal/agent`：任务、步骤、工具、检查点等核心类型。
- `internal/engine`：执行引擎，负责取消传播、并行调度、检查点、对账和状态页。
- `internal/event`：事件总线与订阅，订阅生命周期绑定任务上下文。
- `internal/store`：JSON 文件存储与本地 mock 检查点。
- `cmd/demo`：端到端演示，包含取消、等待不可逆支付、对账与恢复。

## 运行

```bash
go test -race ./...
go run ./cmd/demo /tmp/agentcancel-data
```

演示会在临时目录生成三个 JSON 文件：

- `checkpoint.json`：最后检查点与取消历史。
- `irreversible_calls.json`：所有已发出的不可逆调用及真实结果。
- `reconciliations.json`：取消时在途调用的对账记录。

## 关键语义

- 取消发生时，当前运行步骤标记为 `canceled`，尚未派发的排队步骤标记为 `skipped`。
- 可逆工具收到取消 ctx 后立即返回 `ctx.Err()`；不可逆工具忽略取消、执行到完成。
- `Resume` 会清除上一次运行的取消标记，避免历史取消污染恢复执行。
- 对账记录在拿到真实结果后写入 `outcome`，但状态保持 `pending`，需调用
  `Engine.Reconcile` 显式收尾，确保不可逆副作用有人工确认环节。
