# 工具注册中心

基于 Go 1.24 标准库实现的工具注册与调用编排，无第三方依赖。

## 功能

- **注册中心**（`internal/registry`）：保存工具的参数 Schema、返回 Schema、权限范围与兼容版本。
- **能力协商**（`internal/negotiate`）：智能体调用前先协商能力，校验版本兼容与权限范围。
- **调用编排**（`internal/executor`）：协商 → 参数 Schema 校验 → 执行 → 返回 Schema 校验；工具不兼容时停止执行（`ErrIncompatible`）。
- **JSON 持久化**（`internal/plan`）：旧计划与迁移建议分别持久化到 `data/plans.json`、`data/migrations.json`。
- **工具目录页**（`internal/catalog`）：`GET /tools` 渲染 HTML 目录页，`GET /api/tools` 返回 JSON。
- **能力探测 mock**（`internal/mockprobe`）：本地模拟探测响应，另提供 `GET /probe?tool=<name>` 联调接口。

## 运行

```sh
go run ./cmd/registryd -addr 127.0.0.1:19341
# 打开 http://127.0.0.1:19341/tools
```

## 测试

```sh
go test ./...
```
