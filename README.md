# 20261204

Repository initialized for 20261204.

## 检索策略置信度逐级升级系统（escsearch）

纯 Go 1.24 标准库实现（零第三方依赖）的置信度驱动分级检索演示：
从低成本召回逐级升级，只有证据不足（置信度低于门槛）才增加召回/重排预算；
预算耗尽后停下来，通过本地 mock 规则生成澄清问题，不调用任何真实模型。

### 升级链路（成本递增）

| 级别 | 名称 | 成本 | 行为 |
| --- | --- | --- | --- |
| L1 | 基础召回 | 1 | 本地 BM25，TopK=3，无查询扩展 |
| L2 | 扩大召回 | 2 | 同义词/短语扩展，TopK=6 |
| L3 | 重排 | 3 | 本地 mock 精排候选 |
| L4 | 深度重排 | 5 | 深度重排权重，TopK=8 |

每一级执行后都会记录：升级原因、扣减成本、剩余预算、置信度与新增证据；
达到预算上限（余额不足以支付下一级）或走完最高级别仍不达标时，链路硬停并发起 mock 澄清。

### 快速开始

```bash
# CLI 演示（同步执行并打印每级原因/预算/证据）
go run ./cmd/demo -query "容器 OOMKilled 内存排查"
go run ./cmd/demo -query "性能" -budget 3   # 小预算演示澄清问题

# HTTP 服务 + 策略看板
go run ./cmd/server -addr :8080 -data data/sessions
# 浏览器打开 http://localhost:8080/
```

### HTTP 接口

- `GET  /api/strategy`：策略页数据（级别成本、置信度门槛、暂停与 mock 规则说明）
- `POST /api/sessions`：发起检索，body `{"query":"...","budget":10}`（budget 可选）
- `GET  /api/sessions`：会话列表
- `GET  /api/sessions/{id}`：会话详情（状态、预算、置信度、澄清问题）
- `GET  /api/sessions/{id}/decisions`：逐级决策与新增证据
- `POST /api/sessions/{id}/pause`：在级别之间暂停链路
- `POST /api/sessions/{id}/resume`：恢复链路
- `POST /api/sessions/{id}/cancel`：取消会话
- `GET  /`：内嵌策略看板（`embed` 打包，单二进制即可运行）

### 持久化

每个会话写入 `data/sessions/<id>.json`，采用临时文件 + rename 原子替换；
每产生一级决策立即落盘，进程重启后可通过 `GET /api/sessions` 读取历史。

### 目录结构

```
internal/retrieval/  语料、CJK/拉丁分词、BM25、查询扩展、mock 重排、置信度
internal/strategy/   级别配置、预算引擎、暂停控制、本地 mock 澄清
internal/store/      JSON 文件原子持久化
internal/api/        HTTP 接口与 embed 看板
cmd/server           HTTP 服务入口
cmd/demo             CLI 演示入口
```

### 测试

```bash
go test ./...          # 单元 + HTTP 接口测试
go test -race ./...    # 并发竞态检测（暂停/恢复/取消）
```
