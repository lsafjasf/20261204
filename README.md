# 工作流定义升级编排（Go 标准库实现）

仅依赖 Go 1.24 标准库的工作流升级系统：识别节点的新增、删除与语义变化，
运行中实例绑定旧版本定义直到结束，迁移前模拟状态差异，无法自动映射的步骤
进入人工队列，历史记录只追加不可重写，并提供可操作的升级预览页。

## 运行

```bash
go run ./cmd/wfupgrade -data ./data -addr :8080
# 打开 http://localhost:8080
go test ./...
```

首次启动自动播种 mock 的 v1 工作流 `order-fulfillment` 与两个运行中实例。

## 设计要点

- **语义指纹**：`internal/diff` 对节点的 `type + config` 做规范化 SHA-256 指纹；
  名称/描述变化只算 `cosmetic`，配置或类型变化才算 `semantic`，并输出配置路径级差异。
  变更分类：`added` / `removed` / `semantic` / `cosmetic` / `unchanged`。
- **版本绑定**：实例启动时固定 `definitionVersion`，编排时始终读取该版本快照
  （`internal/engine`）；升级发布后老实例继续用旧节点行为跑到结束，新实例才用新版本。
  编排只用 `context`、goroutine、`time.Ticker` 和 channel，支持暂停/恢复与优雅关闭。
- **Mock 节点与升级**：`internal/mock` 提供本地节点执行器（http.call、data.transform、
  notify、approval、gateway）以及一键 mock 升级，覆盖全部变更类型。
- **迁移前模拟**：`internal/migration` 针对每个未完成实例逐剩余节点评估可映射性；
  被删除节点和语义变化节点判定为不可映射并自动入人工队列，报告写入 `simulations.json`。
- **人工队列**：`manual_tasks.json` 持久化，页面可标记“已处理/忽略”，动作记入历史。
- **旧快照保留**：每个版本写入 `definitions/<workflow>-v<n>.json`，重复保存同一版本
  返回 `ErrSnapshotExists`，快照不可覆盖。
- **历史不可重写**：`history.jsonl` 仅以 `O_APPEND` 方式追加，没有任何重写/截断路径；
  实例当前态在 `instances.json`，重启后从日志恢复事件序号。

## JSON 持久化布局

```
data/
├── definitions/<workflow>-v<n>.json  # 不可变版本快照
├── instances.json                    # 实例当前运行态
├── manual_tasks.json                 # 人工队列
├── simulations.json                  # 状态差异模拟报告
├── meta.json                         # 工作流与最新版本
└── history.jsonl                     # 只追加历史事件
```

写入采用临时文件 + 原子 rename；多 goroutine 访问由 `sync.RWMutex` 保护。

## HTTP API

- `GET /api/workflows`、`GET /api/workflows/{id}/versions`、`GET /api/definitions/{id}/{version}`
- `GET /api/diff/{id}/from/{from}/to/{to}`
- `POST /api/workflows/{id}/mock-upgrade`（mock 生成新版本并模拟）
- `POST /api/workflows/{id}/upgrades/preview`（提交自定义节点 JSON 发布并模拟）
- `POST /api/workflows/{id}/instances`、`POST /api/instances/{id}/pause|resume`
- `GET /api/simulations`、`GET /api/simulations/{id}`、`POST /api/simulations/{id}/apply`
- `GET /api/manual-tasks`、`POST /api/manual-tasks/{id}/resolve`
- `GET /api/history`

## 代码结构

```
cmd/wfupgrade       程序入口与演示数据播种
internal/types      领域模型
internal/diff       语义指纹与版本差异
internal/store      JSON 文件持久化与只追加历史
internal/mock       本地节点执行器与升级场景
internal/engine     标准库 goroutine/context 编排
internal/migration  状态差异模拟与人工队列
internal/web        net/http API 与嵌入式预览页
```
