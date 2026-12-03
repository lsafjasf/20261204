# 20261204

Repository initialized for 20261204.

## AI 审计日志自然语言检索

纯 Go 1.24 标准库实现，无第三方依赖。自然语言问题先被本地 mock 计划器
转换为时间、调用者、工具、风险过滤条件并展示查询计划，确认后再执行；
脱敏事件与关联 Trace 存放于 `data/*.json`，日志更新后查询自动重算。

### 运行

```sh
go build -o auditsearch . && ./auditsearch   # 默认 :8080，可用 ADDR=:9090 覆盖
```

打开 http://localhost:8080 进入查询页。

### API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/plan` | 仅生成查询计划（本地 mock），不执行 |
| POST | `/api/execute` | 执行计划，实时重算并按角色过滤字段 |
| GET/POST | `/api/queries` | 列出 / 保存查询（只存问题与计划） |
| POST | `/api/queries/{id}/run` | 运行保存的查询，按当前请求者角色重新过滤 |

### 字段权限（请求头 `X-Role`）

- `viewer`（默认）：tool / risk / summary
- `auditor`：另加 caller 与关联 Trace
- `admin`：全部字段，含脱敏后的 args / result

保存的查询不缓存结果，执行时一律套用当前请求者的字段权限，无法绕过。
