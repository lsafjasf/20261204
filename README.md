# 文档解析编排服务

这是一个仅使用 Go 1.24 标准库实现的文档解析服务。文档进入系统后依次完成：

1. 本地 mock 识别格式。
2. Go 标准库检测加密状态与损坏位置。
3. 按格式选择主解析器。
4. 主解析失败后，只允许该格式注册的兼容解析器接管。
5. 对比主解析与兼容解析结果并标记差异。
6. 将选择依据、解析器版本、失败位置和差异写入 JSON 状态文件。

格式识别和兼容路径建议由进程内启动的 loopback HTTP mock 提供，编排器通过 `net/http` 调用，不依赖外部服务。

## 运行

```bash
go run ./cmd/docparse -data ./data
```

服务默认监听 `http://127.0.0.1:8080`。启动时会在随机本地端口拉起格式/兼容性 mock。

命令行直接导入一个文件：

```bash
go run ./cmd/docparse -data ./data -ingest ./fixtures/broken.pdf
```

上传文档：

```bash
curl -X POST http://127.0.0.1:8080/api/documents \
  -F 'file=@./fixtures/broken.pdf'
```

## API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/documents` | `multipart/form-data` 上传，字段名为 `file` |
| `GET` | `/api/documents` | 列出文档 |
| `GET` | `/api/documents/{id}` | 文档、当前运行和全部修订 |
| `GET` | `/api/documents/{id}/review` | 解析复盘数据：检测、选择依据、两次尝试、差异、回滚 |
| `GET` | `/api/documents/{id}/differences` | 当前版本的差异和汇总 |
| `POST` | `/api/documents/{id}/reparse` | 从已保存源文件生成新修订 |
| `POST` | `/api/documents/{id}/rollback` | 按文件回滚到前一个修订或指定修订 |
| `GET` | `/healthz` | 健康检查 |

回滚到前一个修订：

```bash
curl -X POST http://127.0.0.1:8080/api/documents/{id}/rollback \
  -H 'Content-Type: application/json' \
  -d '{"note":"restore previous parse"}'
```

回滚到指定修订：

```json
{"runId":"run_xxx","note":"restore selected parse"}
```

## 处理约束

- 主解析成功后不会调用兼容解析器。
- 兼容建议必须满足三个条件才会执行：`path=compatibility`、解析器类型为 `compatibility`、解析器 ID/版本/格式槽位与注册表完全匹配。
- 不匹配的建议会写入选择依据，但不会执行。
- 加密文档仍会完成检测和选择，但解析器会以 `encrypted_document` 失败。
- 兼容输出与主解析的部分输出按行计算 `added`、`removed`、`changed`、`compatibility_only` 差异。

当前内置解析器：

- `text-primary@2.2.0` / `text-compat@1.3.0`
- `pdf-primary@2.1.0` / `pdf-compat@1.4.1`
- `docx-primary@2.0.4` / `docx-compat@1.2.2`

## 持久化

运行状态写入 `data/state.json`，上传源文件写入 `data/sources/`。状态文件使用临时文件、`fsync` 和原子重命名更新。关键字段包括：

- 文档识别结果、加密状态和损坏区间。
- 主/兼容解析器的 ID 与版本。
- 完整的选择依据。
- 每次解析尝试的失败阶段、错误码、字节/行号/ZIP entry 偏移。
- 差异项和按文件回滚历史。

## 代码结构

```text
cmd/docparse         可执行入口
internal/api         HTTP 接口
internal/detection   格式、加密和损坏检测编排
internal/mock        本地格式识别/兼容建议 mock
internal/parser      主解析器、兼容解析器和注册表
internal/service     解析流程、复盘和回滚
internal/store       原子 JSON 持久化
internal/textdiff    行级差异计算
```

## 验证

```bash
go test ./...
go vet ./...
```
