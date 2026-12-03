# privacygate · 敏感字段脱敏网关

纯 Go 1.24 标准库实现（无第三方依赖）的模型调用隐私网关。针对不同
**模型**与**用途**应用不同的敏感字段策略，发送前完成脱敏，脱敏失败即
停止调用；模型返回内容会重新检测敏感数据，策略版本变化使相关缓存失效。

## 需求与实现对照

| 需求 | 实现位置 |
| --- | --- |
| 不同模型/用途应用不同敏感字段策略 | `internal/policy`（按 `models`+`purposes`+`priority` 匹配），配置见 `configs/policies.json` |
| 发送前完成脱敏，失败则停止调用 | `internal/mask/engine.go` 的 `SanitizeRequest`；`internal/api/service.go` 中报告 `OK=false` 时返回 `ErrSanitizationFailed`，不调用模型 |
| 策略由 Go 1.24 标准库处理 | 仅用 `regexp`、`crypto/sha256`、`encoding/json`、`net/http` 等标准库；`go.mod` 声明 `go 1.24` |
| 模型返回内容重新检测敏感数据 | `internal/mask/engine.go` 的 `ScanResponse`，在 mock 返回后再次扫描并脱敏 |
| 策略版本变化使相关缓存失效 | 缓存条目带 `policyId`+`policyVersion`；`internal/cache` 的 `Get` 版本不符即判失效并删除，`InvalidateVersion` 批量清理 |
| 发送预览页通过接口读取 | `web/index.html` 调用 `POST /v1/preview` 读取脱敏后载荷与命中报告，不触发模型调用 |
| 策略升级清理旧缓存 | `POST /v1/policies/reload` → `Service.UpgradePolicies`，检测到版本变化时 `cache.Clear()` |
| 脱敏命中与缓存版本落到 JSON 文件 | 缓存：`data/cache/<key>.json`；审计：`data/audit.jsonl`（每行一个 JSON 文档），均记录命中、策略快照与缓存版本 |
| 记录脱敏策略命中与策略快照 | `model.AuditRecord` 内含 `RequestReport`/`ResponseReport` 的 `Hit` 列表与 `PolicySnapshot` |
| 返回中的敏感样例来自本地 mock | `internal/llm/mock.go` 读取 `configs/mock_responses.json`，无任何网络调用 |

## 脱敏模式

- `redact`：整体替换为 `[REDACTED]`
- `partial`：保留首尾，中间打码（如 `138*****678`）
- `hash`：替换为 `sha256:` 前缀的摘要
- `block`：禁止出现，命中即判定脱敏失败并停止调用

## 接口

| 方法与路径 | 说明 |
| --- | --- |
| `POST /v1/preview` | 发送预览：返回脱敏后载荷、命中报告与 `wouldCallModel` |
| `POST /v1/chat` | 完整管线：脱敏 →（失败即 422 停止）→ mock 模型 → 返回重检 → 缓存 → 审计 |
| `GET  /v1/policies` | 查看当前策略及版本 |
| `POST /v1/policies/reload` | 重载策略、返回版本变化并清理旧缓存 |
| `GET  /v1/audit` | 读取审计记录（命中与策略快照） |
| `GET  /` | 发送预览页 |

## 运行

```bash
go run ./cmd/server -addr :8080 \
  -policies configs/policies.json \
  -mock configs/mock_responses.json \
  -data data
```

打开 `http://localhost:8080/` 使用预览页，或直接调用接口：

```bash
curl -s -X POST localhost:8080/v1/chat -H 'Content-Type: application/json' -d '{
  "model": "chat-model",
  "purpose": "general",
  "messages": [{"role": "user", "content": "回电 13812345678"}],
  "fields": {"user": {"phone": "13812345678"}}
}'
```

## 测试

```bash
go test ./... -count=1
go vet ./...
```

覆盖策略匹配与版本变更检测、四种脱敏模式、失败中止、返回内容重检、
缓存版本失效与升级清理、审计落盘以及 HTTP 层状态码。
