# 20261204

Repository initialized for 20261204.

## 外部事件订阅：游标、断线恢复与去重

纯 Go 1.24 标准库实现（无第三方依赖）的事件订阅服务。外部事件系统、乱序与
Schema 样例均由本地 mock 提供；游标记录与断线恢复由标准库的 channel、
`context`、`net/http`、`encoding/json` 等原语承载。

### 能力

- **游标留档**：每确认一个事件就把最后确认事件写入 `cursor.json`（原子写）。
- **断线恢复**：重连时以最后确认序号调用 `Subscribe(afterSequence)`，源端只回放
  该游标之后的事件；状态页展示恢复起点（序号 + 事件 ID + 源端高水位）。
- **去重**：按事件 ID 与序号双重判重，重复投递直接丢弃，判定记录写入 `dedup.json`。
- **乱序处理**：未到期望序号的先进事件进入重排缓冲，按序号严格顺序补齐后再处理。
- **Schema 隔离**：处理器按精确 schema（如 `order.created/v1`）注册，升级后的
  `v2` 消息不会被旧处理器消费，而是记入 `rejected.json` 死信档。
- **可暂停恢复**：`/api/pause` 暂停处理与重连，`/api/resume` 从原游标继续。
- **状态页**：`GET /` 为 HTML 仪表盘，`GET /api/status` 为同数据的 JSON 接口。

### 目录结构

| 路径 | 职责 |
| --- | --- |
| `cmd/demo` | 演示程序，构造乱序/重复/schema 升级/断线场景并启动 HTTP 服务 |
| `internal/event` | 事件信封与 schema 版本解析 |
| `internal/registry` | 精确 schema 版本的处理器注册表，拒绝不兼容消息 |
| `internal/mocksource` | 本地 mock 事件源：投递脚本、乱序/重复、断线与按游标回放 |
| `internal/subscriber` | 订阅循环：游标、去重、重排、暂停/恢复、重连退避 |
| `internal/store` | `cursor.json` / `dedup.json` / `rejected.json` 原子持久化 |
| `internal/api` | 状态页与控制接口（`net/http` 增强版 ServeMux） |

### 运行

```bash
go run ./cmd/demo -addr :8080 -data data
```

- 打开 `http://localhost:8080/` 查看订阅状态与断线恢复位置。
- 接口：
  - `GET  /api/status` 订阅状态 JSON
  - `POST /api/pause` 暂停恢复/处理
  - `POST /api/resume` 继续
  - `POST /api/disconnect` 模拟外部系统断线
- 留档文件位于 `-data` 目录：`cursor.json`、`dedup.json`、`rejected.json`。

### 测试

```bash
go test ./... -race
```

覆盖：精确 schema 分发与 v2 拒识、乱序缓冲与严格顺序、序号/ID 双重去重、
按游标断线回放、暂停与继续、重启后从 JSON 归档重建游标与去重集合、
重复断线不 panic、空闲断线自动恢复到 running。
