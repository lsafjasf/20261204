# deprecation — 模型 / API 版本下线治理

仅使用 Go 1.24 标准库实现。覆盖下线全流程：依赖扫描 → 迁移计划与
本地 mock 模拟 → 未迁移依赖阻断下线 → 请求级版本隔离 → 失败自动回滚
并保留未完成请求 → 隔离/回滚记录落盘 JSON → 迁移页通过接口读取。

## 运行

```sh
go build -o deprecation .
./deprecation -addr :8080 -data data -seed
```

- `-seed` 注册 `gpt-a:1` / `gpt-a:2` 两个版本并在 `workspace/` 生成
  提示词、Schema、工具、调用方示例文件。
- 打开 `http://localhost:8080/` 进入迁移页（页面全部通过接口读取）。

## 工作流程

1. **扫描**：`POST /api/scan {"versionId":"gpt-a-1","dir":"workspace"}`
   扫描 prompt / schema / tool / caller 四类依赖。
2. **计划 + 模拟**：`POST /api/plans {"from":"gpt-a-1","to":"gpt-a-2"}`
   每个依赖用本地 mock 响应做兼容性模拟，输出迁移动作
   （auto-migrate / manual-review / incompatible）。
3. **阻断**：`POST /api/deprecate {"versionId":"gpt-a-1"}` 存在未迁移
   依赖时返回 409 并列出阻断项；`POST /api/dependencies/migrate`
   标记迁移完成后方可下线。
4. **隔离**：`POST /api/assign` 切换模型流量版本；`POST /api/requests`
   的每个请求都绑定发请求时刻的配置快照，互不影响。
5. **回滚**：请求失败时自动切回旧配置，未完成请求内容保存在
   回滚记录中。

## 记录

所有版本、依赖、计划、请求隔离与回滚记录写入
`<data>/records.json`（原子写：临时文件 + rename）。

## 接口一览

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/state` | 迁移页数据源：版本/依赖/计划/记录 |
| POST | `/api/versions` | 注册版本 |
| POST | `/api/scan` | 扫描依赖 |
| POST | `/api/plans` | 生成迁移计划并 mock 模拟 |
| POST | `/api/dependencies/migrate` | 标记依赖已迁移 |
| POST | `/api/deprecate` | 下线（有未迁移依赖则阻断） |
| POST | `/api/assign` | 切换模型流量版本 |
| POST | `/api/requests` | 发送隔离请求（失败自动回滚） |
