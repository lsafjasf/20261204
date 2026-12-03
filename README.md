# Prompt Policy Studio

提示词规则冲突检测、可解释裁决与版本治理工作台。系统、开发者、用户和工具四层指令的优先级由 Go 1.24 标准库校验；冲突样例、候选回答与影响回放全部来自本地 mock，不依赖外部模型或网络服务。

## 启动

```bash
go run .
```

打开 <http://localhost:8080>。默认状态文件为 `data/prompt-governance.json`，可用环境变量覆盖：

```bash
PROMPT_GOVERNANCE_ADDR=:9090 PROMPT_GOVERNANCE_DATA=/tmp/prompt-state.json go run .
```

项目仅使用 Go 标准库与原生 HTML/CSS/JavaScript，无构建步骤、无第三方依赖。

## 功能

- **规则编辑**：分组编辑 system / developer / user / tool 规则。保存任一规则后立即重检，并展示受影响 mock 样例及修改前后的回答。
- **冲突裁决**：识别同一议题下的互斥指令，按 `system(4) > developer(3) > user(2) > tool(1)` 生成胜出规则、覆盖规则、受影响样例和逐条裁决理由。
- **发布门禁**：未解决冲突、优先级校验失败或样例集合失败都会阻止发布；发布版本写入不可变历史快照。
- **样例影响**：5 个本地 mock 场景、20 条候选回答。选中回答随生效规则和已采纳裁决变化。
- **版本对比**：历史版本与当前草稿之间比较规则差异、冲突新增/移除/状态变化与样例回答变化。
- **回滚校验**：回滚前按当前样例集合重新验证候选版本规则；失败时返回样例检查明细且不修改当前规则。
- **JSON 回读**：冲突详情、完整治理状态和原始持久化文件均可从本地 JSON 重新读取。
- **持久化**：裁决理由、采用时间、操作者、受影响样例、历史版本快照与审计事件全部写入 JSON。

## 核心 API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/state` | 当前规则、冲突、样例、版本摘要和统计 |
| `POST` | `/api/rules/{id}` | 更新规则并返回受影响样例与冲突变化 |
| `GET` | `/api/conflicts` | 冲突快照回读 |
| `GET` | `/api/conflicts/{id}` | 单条冲突 JSON 回读 |
| `POST` | `/api/conflicts/{id}/resolve` | 采纳单项可解释裁决 |
| `POST` | `/api/conflicts/resolve-all` | 批量采纳裁决 |
| `POST` | `/api/publish` | 通过门禁后发布新版本 |
| `POST` | `/api/versions/compare` | 比较历史版本或 `draft` |
| `POST` | `/api/versions/{id}/rollback` | 校验样例集后回滚规则 |
| `GET` | `/api/versions/{id}` | 历史版本完整快照 |
| `GET` | `/api/persistence` | 读取原始 JSON 状态文件 |

## 测试

```bash
go test -race ./...
go vet ./...
```

测试覆盖优先级表校验、冲突解释链、规则编辑影响、发布门禁、裁决理由持久化、API 回读、历史版本比较，以及样例校验失败时阻止回滚。
