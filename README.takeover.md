# 模型 → 人工接管服务

模型执行过程中需要人工接管时，本服务把**当前目标、已完成动作、失败原因、待审批步骤**
完整交给操作者；接管后模型无法继续执行任何副作用，交还控制时会重新校验状态与权限。
全部实现只使用 **Go 1.24 标准库**，无第三方依赖。

## 设计要点

- **接管上下文**：`HandoverContext` 一次性返回当前目标、已完成动作、失败原因、待审批项，并带接管时间。
- **副作用闸门**：`ExecuteSideEffect` 是模型副作用的唯一入口；人工持控期间一律拦截，不执行副作用，并写入失败记录。
- **状态机**：控制状态在 `model` / `human` 间切换，每次切换都生成可搜索的交接记录（含时间戳）。
- **交还重校验**：交还模型前运行多项检查（会话存活、人工持控、双方权限、目标存在、待审批已清零）；任一失败则保持人工持控并返回完整报告。
- **本地 mock 计划**：模型计划通过 `embed` 的 `sample_plan.json` 提供，无网络调用。
- **JSON 持久化**：每类数据独立成文件，写入采用「临时文件 + fsync + rename」原子替换。
- **操作台即接口**：所有操作仅通过 HTTP JSON API 完成，没有直接改文件或控制台入口。

## 目录结构

```
main.go                         程序入口（net/http，优雅关停）
internal/domain/                领域模型、状态枚举、错误、ID 生成
internal/store/filestore.go     JSON 文件存储（原子写、读写锁）
internal/mockplan/              本地 mock 计划（embed sample_plan.json）
internal/control/               接管状态机、权限策略、副作用拦截、重校验、搜索
internal/httpapi/               操作台 HTTP 接口
data/                           运行时生成的 JSON 集合文件
```

## 运行

```bash
go run . -addr :8080 -data ./data
# 或
go build -o takeoverd . && ./takeoverd -addr :8080 -data ./data
```

请求通过两个请求头标识身份：`X-Actor-Role`（`model` 或 `human`）与 `X-Actor-Id`。

## 主要接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/sessions` | 模型从 mock 计划创建会话并生成待审批项 |
| GET  | `/api/sessions/{id}/context` | 查看接管上下文 |
| POST | `/api/sessions/{id}/takeover` | 人工接管（返回完整上下文 + 交接记录） |
| POST | `/api/sessions/{id}/side-effects` | 模型副作用入口（人工持控时返回 409 并记录） |
| POST | `/api/sessions/{id}/actions` | 记录已完成/失败动作 |
| POST | `/api/sessions/{id}/failures` | 记录失败原因 |
| POST | `/api/approvals/{id}/decision` | 人工批准/驳回待审批项 |
| POST | `/api/sessions/{id}/return` | 交还模型（先重校验，失败返回 409 + 报告） |
| GET  | `/api/handovers` | 搜索交接记录（`q`、`kind`、`sessionId`、`actorId`、`from`、`to`） |
| GET  | `/api/plan` | 查看本地 mock 计划 |

## 端到端示例

```bash
SID=$(curl -s -X POST localhost:8080/api/sessions \
  -H 'X-Actor-Role: model' -H 'X-Actor-Id: model-1' | jq -r .id)

# 人工接管，拿到目标/动作/失败/待审批
curl -s -X POST localhost:8080/api/sessions/$SID/takeover \
  -H 'X-Actor-Role: human' -H 'X-Actor-Id: op-1' \
  -H 'Content-Type: application/json' -d '{"reason":"manual gate"}'

# 此时模型副作用被拦截（409，allowed=false，并落失败记录）
curl -i -X POST localhost:8080/api/sessions/$SID/side-effects \
  -H 'X-Actor-Role: model' -H 'X-Actor-Id: model-1' \
  -H 'Content-Type: application/json' -d '{"name":"run-migration"}'

# 审批清零后交还，重校验通过才回到 model
curl -s -X POST localhost:8080/api/sessions/$SID/return \
  -H 'X-Actor-Role: human' -H 'X-Actor-Id: op-1'

# 搜索交接记录（均带接管/交还时间）
curl -s 'localhost:8080/api/handovers?kind=takeover' \
  -H 'X-Actor-Role: human' -H 'X-Actor-Id: op-1'
```

## 数据文件

写入 `-data` 目录，每类一个 JSON 文件：

- `sessions.json`：会话聚合与当前控制状态
- `completed_actions.json`：已完成动作
- `failure_reasons.json`：失败原因（含被拦截的副作用尝试）
- `pending_approvals.json`：待审批/已裁决步骤
- `handover_records.json`：可搜索的交接记录，每条含 `at` 时间戳与重校验报告

## 测试

```bash
go test ./... -race
```
