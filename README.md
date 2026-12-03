# 模型容量规划

按历史峰值与服务等级预测下周并发缺口，给出预留、排队、分批执行三种方案及成本。
仅使用 Go 标准库（Go 1.24+），流量与模型建议由本地 mock 接口提供。

## 运行

```sh
go run .            # 默认 :8080，可用 ADDR=:8090 覆盖
```

打开 http://localhost:8080 进入规划页。

## 规则

- 预测重算只刷新未锁定容量（`source=forecast`），人工承诺（`locked=true`）不被覆盖。
- 配额仅在方案获批（`POST /api/plans/approve`）后改变，并留痕于 `approvedPlans`。
- 未锁定容量与旧承诺持久化在 `data/state.json`，规划页通过 `GET /api/state` 回读。

## 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/forecast?model=&level=` | 预测下周缺口并刷新未锁定容量，返回三种方案及成本 |
| POST | `/api/commitments` | 登记人工承诺（锁定） |
| POST | `/api/plans/approve` | 批准方案，改变配额 |
| GET | `/api/state` | 回读配额、容量记录与已批方案 |
| GET | `/api/mock/traffic?model=` | 本地 mock 流量历史 |
| GET | `/api/mock/suggestions` | 本地 mock 模型建议 |
