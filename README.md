# 三作用域记忆系统（Go 1.24 标准库）

用 Go 1.24 标准库实现的记忆管理服务，区分三类记忆作用域，在写入前完成
作用域与有效期校验，支持跨项目显式授权、过期/错误记忆撤销与使用记录追踪，
记忆面板通过接口读取。无任何第三方依赖。

## 记忆作用域与有效期

| 作用域 | 含义 | 默认 TTL | TTL 上限 |
| --- | --- | --- | --- |
| `preference` | 用户偏好，跨任务长期有效 | 30 天 | 90 天 |
| `task_fact` | 任务事实，绑定具体项目 | 7 天 | 30 天 |
| `temp_context` | 临时上下文，快速失效 | 10 分钟 | 30 分钟 |

写入前校验规则（任一不满足即拒绝入库，并在摄取报告中留痕）：

- 作用域必须是上述三种之一；
- `project_id`/`key`/`value` 等必填字段不能为空；
- TTL 必须为正且不超过该作用域上限；
- mock 标记 `erroneous=true` 的错误候选直接拒绝；
- 候选自带的过期时刻若已过，按过期候选拒绝。

## 关键设计

- **过期记忆不影响回答**：召回只返回 `未撤销 && 未过期` 的记忆，过期记忆
  不会进入回答，也不会产生使用记录。
- **跨项目召回需显式授权**：普通召回只返回调用方本项目记忆；显式指定
  `target_project` 时必须存在 `source -> caller` 的有效授权，否则返回
  `ErrGrantRequired`（HTTP 403）。授权支持过期与撤销。
- **撤销与审计**：记忆和授权均可撤销，撤销原因留痕；每次用于回答的记忆
  都写入一条使用记录，跨项目使用会关联授权 ID。
- **JSON 持久化**：`memories.json`、`grants.json`、`usage_records.json`
  三个文件分别保存记忆、授权、使用记录；写入采用临时文件 + 原子 rename。
- **面板基于接口**：`PanelReader` 接口提供面板快照，HTTP 层只依赖接口，
  不直接触碰存储文件。
- **本地 mock 候选源**：`CandidateSource` 接口 + `LocalMock`（读取本地
  JSON），mock 数据内含正常、非法作用域、TTL 越界、过期、错误五类候选。

## 目录结构

```
internal/memoryscope/
  types.go       作用域、记忆、候选、授权、使用记录类型与错误
  clock.go       时钟抽象（测试可注入固定时钟）
  store.go       存储接口
  filestore.go   JSON 文件存储（原子写入）
  mock.go        本地 mock 候选源
  service.go     写入前校验与候选摄取
  recall.go      召回、跨项目授权、撤销
  answer.go      回答组装与使用记录追踪
  panel.go       PanelReader 接口与面板快照
  http.go        HTTP 接口（Go 1.22+ 方法路由）
cmd/memorydemo/  可运行的端到端演示
```

## 运行演示

```bash
go run ./cmd/memorydemo -data ./data -addr :8080
```

演示会依次执行：摄取 mock 候选（含拒绝明细）→ 同项目回答 → 未授权跨项目
召回被拒 → 创建授权后跨项目回答 → 撤销错误记忆 → 打印使用记录与面板快照，
随后启动 HTTP 服务。传 `-addr ""` 只跑流程不启动服务。

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/panel` | 面板快照（通过 `PanelReader` 接口读取） |
| GET | `/usage` | 使用记录 |
| POST | `/ingest` | 摄取候选（body: `{"candidates":[...]}`） |
| POST | `/recall` | 召回（跨项目需带 `target_project` 且已授权） |
| POST | `/answer` | 基于可用记忆生成回答并记录使用 |
| POST | `/grants` | 创建跨项目授权 |
| POST | `/revoke-memory` | 撤销记忆 |
| POST | `/revoke-grant` | 撤销授权 |

```bash
curl -s localhost:8080/panel
curl -s -X POST localhost:8080/recall \
  -d '{"caller_project":"project-gamma","target_project":"project-beta"}'
```

## 测试

```bash
go test ./...
go test -race ./...
```

覆盖：写入校验（非法作用域/错误候选/过期/TTL 越界/缺字段）、作用域隔离、
过期记忆排除、跨项目授权与撤销、授权过期、错误记忆撤销、mock 摄取报告、
HTTP 403 与面板读取。
