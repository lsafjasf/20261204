# 工具发现页（Tool Discovery）

根据任务意图在注册中心查找候选工具，展示权限、成本、延迟和输出契约；仅做发现与本地 mock 回放，
不执行任何真实工具调用。全部逻辑仅使用 Go 1.24 标准库实现，无第三方依赖。

## 运行

```bash
go run ./cmd/discovery -registry=data/registry.json -plans=data/plans -addr=:8080
```

打开 `http://localhost:8080/?q=weather` 查看发现页。

## HTTP 接口

- `GET /api/discover?q=天气&capabilities=weather.forecast&scopes=geo:read&maxCost=3&maxP95=1000`
  按任务意图返回候选工具、命中信息、约束拦截原因与冲突分组。
- `GET /api/replay?toolId=weather-skyline&capability=weather.forecast`
  从本地 JSON 录像回放输出契约样例，不发起网络调用。
- `POST /api/plans`：用户从冲突工具中选择后，生成 `pending_confirmation` 待确认计划（JSON 落盘）。
- `GET /api/plans?id=plan-...`：回读计划并校验推荐是否仍有效（版本/权限变更会失效）。
- `GET /plans/{id}`：计划回读页面；`GET /` 为发现页面。

## 数据文件

- `data/registry.json`：工具注册中心，包含每个工具的权限（`requiredScopes`）、成本（`cost`）、
  延迟（`latency`）和输出契约（`outputContract`）。
- `data/mocks/*.json`：冲突工具能力的本地 mock 录像。
- `data/plans/*.json`：待确认计划及其版本/权限指纹快照。

## 需求映射

- 意图到候选工具的匹配由 Go 1.24 标准库实现并由 `go test` 校验：
  `internal/discovery`（`strings`、`strconv`、`sort` 等，无任何外部包）。
- 多工具能力冲突时按能力并列比较（`ConflictGroups`），用户选择后才生成待确认计划。
- 计划保存工具版本与 `requiredScopes` 的 SHA-256 指纹；注册中心中工具版本或权限改变后，
  回读接口返回 `valid=false` 及具体失效原因。
- mock 回放包 `internal/mockreplay` 不导入任何 `net*` 包，并有静态测试保证离线。
- `go.mod` 固定 `go 1.24`，`go mod graph` 无第三方模块。

## 测试

```bash
go test ./... -count=1
go vet ./...
```

## 目录结构

```
cmd/discovery        HTTP 服务入口
internal/registry    JSON 注册中心加载、严格校验、版本/权限指纹
internal/discovery   意图分词、匹配打分、约束拦截、冲突分组
internal/mockreplay  本地 mock 录像回放（离线）
internal/plan        待确认计划生成、持久化、失效回读
internal/server      发现页与 JSON API
web/templates        HTML 模板（go:embed）
data                 注册中心、mock 录像、计划 JSON
```
