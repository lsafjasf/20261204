# 20261204

Repository initialized for 20261204.

## 跨语言检索演示（Go 1.24，仅标准库）

三种语言关注点在代码中显式分离：

- 问题语言：检索时由 `internal/langdetect` 检测（也可在接口中显式指定）
- 文档语言：`internal/mock` 语料中每篇文档自带语言标签
- 术语表语言：`internal/glossary` 中独立的 source/target 术语对，带内容哈希版本

翻译改写只用于召回：匹配可以命中翻译后的词，但返回结果始终是文档原文
（标题、正文、来源链接均不替换）。低置信翻译来自本地 mock 回退，术语冲突
来自术语表多候选，二者在接口和页面上分开面板展示。用户可锁定某个术语的译法，
锁定译法与当时的术语表版本一起原子写入 JSON 文件，并可一键重跑受影响的历史查询。

### 运行

```bash
go run ./cmd/xling -addr :8080 -locks data/term-locks.json
```

打开 `http://localhost:8080/`，页面完全通过下列 JSON 接口工作：

- `POST /api/search` 跨语言检索（自动/显式问题语言、可选目标语言）
- `POST /api/rerun/{queryId}` 用当前术语表与锁定重跑历史查询
- `GET /api/conflicts` 术语冲突列表与术语表版本
- `GET /api/glossary` 术语表快照
- `GET|POST /api/locks`、`DELETE /api/locks` 锁定译法管理（落 JSON）
- `GET /api/health` 健康检查

### 代码布局

- `internal/langdetect` 基于 `unicode` 脚本范围与停用词的语言检测
- `internal/glossary` 术语表、冲突检测与确定性版本哈希
- `internal/termlock` 锁定译法的 JSON 持久化（含术语版本与过期标记、原子写）
- `internal/mock` 本地多语言语料与确定性 mock 翻译改写器
- `internal/retrieval` 检索引擎：翻译仅用于召回、结果保留原文、查询历史与重跑
- `internal/server` HTTP API 与嵌入式静态页面

### 测试

```bash
go test ./...
```
