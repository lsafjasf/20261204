# 长任务租约与 Fencing Token（Go 1.24 标准库）

纯标准库实现的长任务执行框架。同一任务任意时刻只允许一个有效执行者，
租约过期后新实例可接管，旧实例的写入凭 fencing token 被拒绝；用户取消会
清理租约与未开始步骤；执行者状态可通过 HTTP 回读；租约续期异常可在本地
mock 中注入。

## 需求映射

- 单执行者 + 租约：`internal/lease`，TTL 到期前持有者可续期，到期后他人可接管。
- Fencing token：每次接管单调递增；任务的每次写操作都先过 `CheckWritable`，
  token 不匹配返回 `ErrFencingViolation`，旧实例无法再写。
- Go 1.24 标准库后端：`internal/store` 用 `os.Root`（Go 1.24 引入）做目录作用域，
  `encoding/json` 持久化，`flock` 做跨进程互斥，原子写（临时文件 + rename）。
- JSON 版本留存：每次写保留上一版到 `versions/vN.json`，存储侧维护单调修订号；
  接管事件追加到 `takeovers/history/*.json`，不可变。
- 取消清理：`task.Service.Cancel` 终止租约并把所有未开始步骤标记为 `canceled`，
  进行中/已完成步骤保留。
- 状态页回读：`internal/httpapi` 提供 JSON API 与 `text/html` 状态页。
- 续期异常 mock：`task.MockRenewer` 可按次数或谓词注入失败，`Executor.Healthy()`
  反映心跳是否仍在续期。

## 目录

```
internal/store   JSON 文件存储、版本留存、每任务 flock、os.Root 作用域
internal/lease   租约、TTL、fencing token、接管判定与接管历史
internal/task    多步骤任务、带 fencing 的写入、执行者与心跳、mock 续期
internal/httpapi net/http 状态页与 JSON 接口
cmd/demo         端到端场景演示
cmd/server       可启动的 HTTP 服务
```

## 落盘结构

```
data/
  tasks/<id>/
    task/current.json          当前任务文档
    task/versions/v1.json ...  任务历史版本
    lease/current.json         当前租约（含 fencing token、phase）
    lease/versions/v1.json ... 旧实例租约快照
    takeovers/history/000000.json  接管记录（只在过期接管时追加）
  locks/task_<id>.lock         跨进程互斥锁
```

## 运行

```bash
go run ./cmd/demo                 # 打印接管、fencing 拒绝、取消、mock 续期失败
go run ./cmd/server -addr :8080 -data ./data

curl -X POST localhost:8080/tasks -d '{"id":"t1","steps":["a","b","c"]}'
curl localhost:8080/tasks/t1                 # JSON
curl -H 'Accept: text/html' localhost:8080/tasks/t1   # HTML 状态页
curl -X POST localhost:8080/tasks/t1/cancel -d '{"reason":"user cancel"}'
curl localhost:8080/tasks/t1/takeovers
```

## 测试

租约与任务的时序测试使用 Go 1.24 的 `testing/synctest` 做确定性的虚拟时间推进，
不依赖真实睡眠：

```bash
go test ./...
go test -race ./...
```
