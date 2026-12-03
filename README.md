# 20261204

## 主备模型对冲调用（Go 1.24 标准库）

高延迟请求可向备用模型发起对冲调用。本实现只用 Go 1.24 标准库
（`context`、`net/http`、`net/http/httptest`、`sync`、`sync/atomic`、
`encoding/json` 等），两路模型响应均由本地 `httptest` mock 供给，
无任何第三方依赖。

### 设计要点

- 统一 Schema：主备两路共用 `internal/schema` 中的请求、响应与资源页结构，
  客户端与服务端双侧校验 Schema 版本、请求 ID 一致性与权限边界
  （`standard`/`admin`，管理员操作仅 `admin` 角色可执行）。
- 对冲竞速：主路先发起，超过 `HedgeDelay` 未返回则发起备用路；
  主路在阈值前快速失败时立即补拉备用路。只接受**首个同时满足同一 Schema
  与权限边界**的结果，违规响应（Schema 不匹配、403 等）不会胜出。
- 取消与资源回查：胜出后立即 `cancel()` 另一路；被取消的一路在 mock 端
  记录已经产生的部分 token 消耗，客户端通过 mock 返回的资源页
  （`GET /resources?request_id=...`，分页结构）回查实际消耗。
- 计费不重复：账本按各模型单价与**实际** token 消耗计价，只有胜出方
  出账一次；对落败方或重复生成的再次出账返回 `ErrAlreadyBilled`，
  并在 `duplicate_charges` 中保留被拦截的审计记录。
- JSON 落盘：胜出方通过 `hedge_winner` 标记，连同两路成本、取消状态与
  重复计费拦截记录写入 `artifacts/hedge-billing.json`；资源页写入
  `artifacts/resource-pages.json`。

### 目录结构

- `internal/schema`：统一请求/响应/资源页 Schema、权限与校验。
- `internal/mockserver`：本地 `httptest` mock 模型，模拟延迟、
  Schema/权限违规开关、取消时的部分消耗记录与分页资源页。
- `internal/hedge`：对冲客户端，负责竞速、取消、资源回查与记账编排。
- `internal/billing`：按实际消耗计价、胜出方单次出账、重复计费审计与 JSON 持久化。
- `cmd/demo`：端到端演示。

### 运行

```bash
go test -race ./...
go run ./cmd/demo
```

演示结束后查看：

- `artifacts/hedge-billing.json`：胜出方（`hedge_winner`）、两路实际成本、
  取消备注与被拦截的重复计费记录。
- `artifacts/resource-pages.json`：两个 mock 模型返回的资源页。
