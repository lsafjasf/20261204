# Capability Router

一个仅使用 **Go 1.24 标准库**的模型能力注册、路由协商与降级演示应用。供应商由本地 mock 实现，不会连接或调用真实模型。

## 功能

- 注册表记录 5 个能力维度：
  - `tool_calling`：工具调用
  - `streaming`：流式输出
  - `structured_json`：结构化 JSON
  - `multimodal`：多模态
  - `context_length`：上下文窗口/token 上限
- 路由前对请求能力与模型声明能力求公共集合，自动选择覆盖面最优的模型。
- 本地 mock 供应商直接执行能力探测；可通过接口模拟能力漂移并重新探测。
- 只有协商通过的能力参数才进入供应商调用：
  - 工具调用：Go 标准库 `go/parser`/`go/ast` 执行本地计算器、字数统计和 echo。
  - 流式输出：`net/http` + `http.Flusher` 输出 SSE。
  - 结构化 JSON：`encoding/json` 生成并校验 JSON。
  - 多模态：`encoding/base64`、`image/png`、`image/jpeg`、`image/gif` 解码并校验图片。
- 能力缺失时生成有序降级链，并移除 `tools`、`stream`、`response_format`、图片二进制或超长上下文，不发送不兼容参数。
- 能力变化后，旧协商令牌在执行前重新验证；必要时重新生成降级链。
- 能力面板用 `✓` / `✗` / `—` 标出可用、缺失和未请求的能力。
- 每次协商或执行出现能力缺失时，将缺失能力与降级链原子写入 JSON 文件。

## 运行

```bash
go run ./cmd/caprouter
```

打开 <http://127.0.0.1:8090>。

也可以直接从仓库根目录运行：

```bash
go run .
```

可选参数：

```bash
go run ./cmd/caprouter \
  -addr 127.0.0.1:8090 \
  -degradations data/capability-degradations.json
```

也支持环境变量 `CAPROUTER_ADDR` 和 `CAPROUTER_DEGRADATION_FILE`。

## 本地 mock 模型

稳定状态下有 4 个模型：

| 模型 | 工具 | 流式 | JSON | 多模态 | 上下文 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `aurora-7b` | ✓ | ✓ | ✓ | ✓ | 32,768 |
| `sprint-3b` | ✗ | ✓ | ✓ | ✗ | 8,192 |
| `vision-4b` | ✗ | ✓ | ✓ | ✓ | 16,384 |
| `pocket-1b` | ✗ | ✗ | ✓ | ✗ | 2,048 |

`POST /api/mock/drift` 会切换一组能力漂移声明并立即探测，例如 Aurora 失去多模态、Sprint 获得工具调用。之后执行使用旧 `negotiation_id` 的请求会返回 `revalidated: true`。

## HTTP API

| 方法与路径 | 用途 |
| --- | --- |
| `GET /api/models` | 模型注册表与带 `✓`/`✗` 的 `capability_panel` |
| `POST /api/probe` | 通过本地 mock 探测供应商能力 |
| `POST /api/mock/drift` | 切换本地 mock 能力漂移并探测 |
| `POST /api/negotiate` | 计算公共能力与降级链，返回 `negotiation_id` |
| `POST /api/run` | 重新验证后执行；流式能力可用时返回 SSE |
| `GET /api/degradations` | 查询已保存的缺失能力与降级链 |
| `GET /api/degradations/file` | 直接读取持久化 JSON 文件 |

执行示例：

```bash
curl -s http://127.0.0.1:8090/api/run \
  -H 'Content-Type: application/json' \
  -d '{
    "prompt": "计算 18 * (7 + 3)",
    "model_id": "pocket-1b",
    "context_length": 40000,
    "tools": [
      {"type": "function", "function": {"name": "calculator"}}
    ],
    "stream": true,
    "response_format": {"type": "json_object"},
    "images": [
      {
        "name": "demo.png",
        "media_type": "image/png",
        "data_base64": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
      }
    ]
  }' | jq
```

Pocket 1B 不支持工具、流式、多模态和 40k 上下文。响应中的 `plan.missing_capabilities` 与 `plan.degradation_chain` 会记录这 4 个降级步骤；实际 provider payload 中 `tools`、`stream`、`images` 已被移除。

## 持久化格式

默认文件为 `data/capability-degradations.json`，由临时文件 + `os.Rename` 原子替换：

```json
{
  "schema_version": 1,
  "updated_at": "2026-12-03T18:12:00Z",
  "records": [
    {
      "id": "plan_...",
      "model_id": "pocket-1b",
      "registry_revision": 1,
      "missing_capabilities": [
        "tool_calling",
        "streaming",
        "multimodal",
        "context_length"
      ],
      "degradation_chain": [
        {
          "order": 1,
          "capability": "tool_calling",
          "action": "remove_tools",
          "removed_parameter": "tools",
          "replacement": "text_only_answer"
        }
      ]
    }
  ]
}
```

## 验证

```bash
go test ./...
go vet ./...
go build ./cmd/caprouter
```

测试覆盖注册表探测、自动路由、参数净化、上下文截断、降级链、JSON 持久化、SSE 和能力漂移后的协商重验证。
