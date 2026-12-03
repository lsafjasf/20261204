# 20261204

Repository initialized for 20261204.

## 模型调用故障恢复台

基于 Go 1.24 标准库（无第三方依赖）的模型调用故障诊断与恢复系统。

### 流程

1. **只读诊断**：提交错误码/模型后，基于错误、历史修复方案（本地 mock）与受影响请求（本地 mock）生成候选恢复步骤，不执行任何动作。
2. **人工确认执行**：填写操作人并确认后，后端才执行重试 / 降级 / 回滚（本地 mock 执行，含 mock 回归判断）。
3. **效果留档**：步骤完成后记录实际效果（resolved / partial / failed）；人工确认、执行结果与效果记录全部落盘到 `data/records.json`。
4. **优先推荐**：后续相同错误码的诊断，自动把历史验证有效（resolved）的方案排在首位推荐。

### 运行

```sh
go run . -addr :8080 -archive data/records.json
# 打开 http://localhost:8080
```

### API

- `POST /api/diagnose` — 只读诊断，入参 `{code, model, message}`
- `GET /api/diagnose/{id}` — 读取诊断快照
- `POST /api/confirm` — 人工确认并执行，入参 `{diagnosisId, stepId, operator}`
- `POST /api/effect` — 记录实际效果，入参 `{executionId, effect, note}`
- `GET /api/records` — 读取留档（确认 / 执行 / 效果）

### 测试

```sh
go test ./...
```
