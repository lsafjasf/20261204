# 失败工具调用的补偿计划（Go 1.24 标准库）

工具执行中途失败后，仅根据**已完成步骤**生成补偿计划：可逆动作走自动补偿，不可逆动作转人工维护页。
全部能力只用 Go 标准库实现（`net/http`、`crypto/rand`、`encoding/json`、`embed`、`html/template`、`sync`、`testing`），无任何第三方依赖。

## 需求与实现对照

- 失败后按已完成步骤生成补偿计划：`internal/saga/executor.go` 在首个失败处停止，失败步骤无副作用、未到达步骤标记 `skipped`，只有 `completed` 步骤进入计划（`internal/saga/planner.go`）。
- 可逆 / 不可逆判定与人工建议：本地 mock 策略 `internal/saga/policy.go`（`MockPolicy` 表驱动），不可逆项带中文人工处置建议。
- 补偿计划交给 Go 1.24 标准库：无外部依赖；HTTP 用 1.22+ 的方法路由（`GET /plans/{id}` 等）。
- 新幂等键 + 保留原失败链：每个补偿动作由 `crypto/rand` 生成全新 `compensationKey`；原始键、参数、错误原样保留在 `failureChain` 与计划 JSON 中，代码路径上不存在重放原计划的入口。
- 不重放整个计划、杜绝重复副作用：`internal/saga/runner.go` 只执行补偿动作；`internal/saga/runtime.go` 的幂等台账对重复键返回 `duplicate-skipped`，重跑只命中去重，副作用台账不新增真实副作用（demo 第 4 步与测试覆盖）。
- 不可逆步骤页可维护：`/irreversible` 聚合视图 + 每个计划的 `/plans/{id}/manual` 维护页，可标记“已解决 / 忽略”并填写备注，POST 后写回同一 JSON（`Store.UpdateManualItem`，原子 rename 落盘）。
- 新幂等键与原失败链写入 JSON：计划文件位于 `artifacts/plans/<plan-id>.json`，也可通过 `/plans/{id}/json` 查看。

## 目录结构

- `internal/saga/`：类型、mock 运行时、可逆性策略、执行器、补偿计划器、补偿执行器、JSON 存储、演示场景。
- `internal/web/`：HTTP 服务与 `go:embed` 页面模板（列表、详情、人工维护、不可逆聚合）。
- `cmd/demo/`：端到端演示入口，跑完正向失败、补偿、幂等重跑后启动维护页。

## 运行

```bash
go test ./...
go run ./cmd/demo -addr :8080 -plans artifacts/plans
```

打开：

- 计划列表：`http://localhost:8080/`
- 不可逆步骤维护：`http://localhost:8080/irreversible`
- 计划 JSON：`http://localhost:8080/plans/<plan-id>/json`

## 演示场景

下单流程 6 步，在第 6 步 `notify_carrier` 注入 503 故障：

1. 已完成的 5 步中，`reserve_inventory`、`charge_payment`、`create_waybill` 可逆，按 LIFO 自动回滚（释放库存、退款、取消运单），各发新幂等键。
2. `send_email`、`dispatch_shipper` 不可逆，进入人工维护页并附处置建议。
3. 再次执行同一补偿计划时，运行时台账拦截重复键，不产生新的真实副作用。
