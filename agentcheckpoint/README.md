# agentcheckpoint

智能体检查点压缩与恢复库，仅依赖 Go 1.24 标准库。

## 能力

- 压缩历史步骤、工具结果和待办：`encoding/json` 序列化后用 `compress/gzip` 压缩（`compressor.go`）。
- 下一步证据与摘要：由本地 mock（`LocalMock`，无网络请求）模拟，证据只保留最后一个只读步骤及其工具结果（`mock.go`）。
- 压缩失败或 mock 失败：原始检查点原样保留并归档为 JSON（`original-*.json`）。
- 版本不兼容：不做压缩，原始检查点连同错误信息归档为 JSON（`incompatible-*.json`）。
- 检查点摘要：单独记录为 JSON（`summary-*.json`）。
- 恢复：解压后只重放无副作用的只读步骤，写步骤一律跳过；恢复页（重放/跳过清单、待办、证据）由 `Restore` 的结果直接提供（`recovery.go`）。

## 结构

- `checkpoint.go`：检查点、步骤、工具结果、待办、证据、摘要类型。
- `version.go`：模式版本与兼容性校验。
- `compressor.go`：gzip 压缩/解压（标准库）。
- `mock.go`：本地证据提供器与摘要生成器，可注入失败。
- `archive.go`：原始检查点、不兼容版本、摘要、压缩结果的 JSON 归档。
- `manager.go`：压缩编排，统一处理失败保留与归档。
- `recovery.go`：恢复与只读步骤重放，产出恢复页。
- `cmd/demo`：成功、mock 失败、版本不兼容、恢复四个场景的演示。

## 运行

```bash
go test ./...
go run ./cmd/demo            # JSON 产物写入 ./demo-output/archive
```
