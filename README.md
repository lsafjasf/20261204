# 20261204

Repository initialized for 20261204.

## 请求合并服务（requestmerge）

相同请求并发到达时合并为一次模型调用，结果广播给所有等待者。仅使用 Go 标准库（go 1.24）。

### 运行

```sh
go run . -addr :8080
```

### 接口

- `POST /generate` — 提交请求，阻塞直到结果广播或客户端取消。
  请求体：`{"prompt","permissions","model_version","participant_id?"}`；
  三者完全一致才合并，`participant_id` 缺省自动生成。
  响应含 `result`、`merge_source`（合并来源）、`merged`、`waiters`。
- `GET /status` — 等待者状态（JSON）：在途合并组、合并来源、等待者列表。
- `GET /history` — 已持久化的合并请求历史（含参与者取消记录）。
- `GET /` — 状态页（HTML），轮询以上接口展示。

### 行为

- 合并键 = 提示词 + 权限 + 模型版本；任一不同则不合并。
- 底层模型调用使用独立 context：某个参与者取消只移除自己，
  不取消其他人的请求；所有参与者离开才取消底层调用。
- 合并请求保留参与者状态（waiting/completed/cancelled），
  参与者取消与合并来源持久化到 `data/state.json`。
- 广播结果从本地 mock（`mock/response.json`）读取，模拟 800ms 延迟。

### 测试

```sh
go test ./... -race
```
