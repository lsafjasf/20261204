# 20261204

Repository initialized for 20261204.

## 智能体任务取消与恢复（Go 1.24）

实现取消信号向排队步骤、并行工具和事件订阅的传播，不可逆调用等待真实结果并进入对账，
检查点本地 mock 存储且只从最后检查点恢复，取消结果可恢复，状态页与 JSON 记录可读取。

详细设计见 [DESIGN.md](DESIGN.md)。

```bash
go test -race ./...
go run ./cmd/demo /tmp/agentcancel-data
```
