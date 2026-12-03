# 20261204

Repository initialized for 20261204.

## 模型调用链追踪服务

Go 1.24 标准库实现（仅 `net/http`、`html/template` 等，无第三方依赖）。

- 统一 Trace ID 贯穿 request / retrieval / tool / response 四个阶段，关联耗时与错误
- 重试 span 作为失败 span 的子节点（`retry_of` 回指），对冲请求互为兄弟并互相登记（`hedged_with`）
- 敏感提示词经本地 mock 摘要器脱敏截断，仅以摘要 + SHA-256 哈希展示与留存
- 父子关系、重试与对冲记录持久化在 `data/traces.json`
- 页面：`/` 批次列表 → `/batches/{id}` 按批次结果 → `/batches/{id}/traces/{traceID}` 调用链页

运行：

```sh
go run .   # 监听 :8080
```
