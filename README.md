# 模型接入层预算服务

仅使用 Go 1.24 标准库实现的本地模型接入层演示。发送前按请求中的实际模型解析
Tokenizer、上下文窗口和输出上限，生成带来源的预算报告；只有预算通过的请求才会
进入本地 mock provider。超限文本片段与 Tokenizer 缓存均落到 JSON 文件。

## 核心能力

- 模型目录按供应商维护上下文窗口、默认/最大输出和 Tokenizer 版本。
- 三家供应商使用不同的 Unicode 分段参数：OpenAI、Anthropic、Google；本地模型
  另有 mock 配置。实现只依赖 `unicode`、`unicode/utf8` 等标准库。
- Tokenizer 是确定性的 Unicode 分段估算，不内置或伪造厂商 BPE 词表；版本号参与
  预算响应与缓存账本。
- 预算公式：`输入 tokens + 输出预留 + 安全余量 <= 上下文窗口`。模型窗口和
  Tokenizer 版本不匹配时不会复用旧缓存。
- 预算响应包含 `sources`：模型目录、Tokenizer、输出限制、预算策略、缓存和片段
  存储文件。
- 超限内容按 `system`、`tools[i]`、`messages[i].content` 路径切出，写入
  `data/overlimit.json`；Token 计数缓存写入 `data/tokenizer-cache.json`。
- `POST /v1/chat` 在超限时返回 `413`，不会调用 provider；预算接口和预算页可以
  单独查看超限报告。
- `cmd/token-samples` 由本地 mock 生成 Token 计数样例，不访问任何外部 API。

## 快速开始

```bash
go test ./...
go run ./cmd/budgetd -addr 127.0.0.1:8080 -data ./data
```

打开 <http://127.0.0.1:8080/budget> 使用预算页。也可以生成 mock 样例：

```bash
go run ./cmd/token-samples -out data/token-count-samples.json
cat data/token-count-samples.json
```

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/budget` | HTML 预算页 |
| `POST` | `/budget` | 表单预算，展示输入分解、来源和超限片段 |
| `GET` | `/v1/models` | 模型目录与 Tokenizer 版本 |
| `POST` | `/v1/budget` | JSON 预算报告，不发送 |
| `POST` | `/v1/chat` | 预算通过后调用本地 mock；超限返回 `413` |
| `GET` | `/v1/fragments` | 已落盘超限片段，可加 `?request_id=` |
| `GET` | `/v1/cache` | 缓存统计与模型 -> Tokenizer 版本账本 |
| `GET` | `/mock/token-samples` | 本地 mock 生成的 Token 计数样例 |

预算请求示例：

```bash
curl -sS http://127.0.0.1:8080/v1/budget \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "openai/gpt-4o-mini",
    "system": "Answer briefly.",
    "messages": [{"role": "user", "content": "hello"}],
    "max_output_tokens": 64
  }'
```

`max_output_tokens` 为 `0` 时使用模型默认输出；超过模型上限会返回
`400 output_limit`，未知模型返回 `400 unknown_model`。

## JSON 状态

`data/tokenizer-cache.json`：

```json
{
  "schema_version": 1,
  "tokenizer_versions": {"openai/gpt-4o-mini": "openai-o200k-segment@v1"},
  "entries": {
    "<text hash key>": {
      "model": "openai/gpt-4o-mini",
      "tokenizer_id": "openai-o200k-segment",
      "tokenizer_version": "v1",
      "kind": "message_content",
      "text_sha256": "...",
      "count": {"tokens": 2, "bytes": 5, "runes": 5},
      "updated_at": "..."
    }
  }
}
```

缓存键不含原文，只保存文本 SHA-256。命中要求模型、Tokenizer ID 和版本完全一致；
Tokenizer 升级后旧条目被删除并立即重算，版本账本同步更新。

`data/overlimit.json` 保存每次请求切出的超限片段，包括路径、Token 数、字节数、
完整文本、预览、SHA-256 和创建时间。两个文件都通过临时文件 + `rename` 原子替换，
写入权限为 `0600`。

## 代码结构

- `internal/tokenizer`：标准库 Unicode 分段与供应商配置。
- `internal/model`：模型目录、窗口/输出限制、请求校验。
- `internal/budget`：预算计算、来源和超限片段切分。
- `internal/state`：JSON 缓存与片段持久化，版本失效。
- `internal/mockprovider`：本地 mock 发送与 Token 样例。
- `internal/access`：预算 -> 落盘 -> 发送的闸门。
- `internal/httpapi`：预算页和 JSON API。
- `cmd/budgetd`、`cmd/token-samples`：服务与样例命令。
