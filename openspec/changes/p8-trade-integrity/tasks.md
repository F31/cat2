# p8-trade-integrity · 任务清单

## 1. 成团加成员

- [x] 1.1 `ApportionPayload` 增加 `pledger_ids`，成团事件带实际认筹人
- [x] 1.2 `trade` 新增 `ListPledgerIDs` 查询
- [x] 1.3 `cube.HandleApportionFormed` 加「快照成员 + 认筹人 + 发起人」，去重
- [x] 1.4 已存在有效成员时跳过（保持猫王/猫蜜角色不被降级）

## 2. 到期退款

- [x] 2.1 去掉「先置未成团再退款」，改为退完才置「已终结」
- [x] 2.2 退款失败保留进行中状态，下一轮调度重试（幂等键不变）
- [x] 2.3 退款/回写失败日志带 group/pledge 维度

## 3. 退款最终态

- [x] 3.1 `Pay` 端口 `Refund` 返回供应商退款单号，新增 `QueryRefund`（PROCESSING/SUCCESS/FAILED）
- [x] 3.2 微信适配器实现退款查询（GET `/v3/refund/domestic/refunds/{out_refund_no}`，统一状态映射）
- [x] 3.3 退款受理后先记「处理中」；立即查询一次，未到账由 `trade.refund_sync` 兜底
- [x] 3.4 只有 SUCCESS 才置成功并发布 `RefundSucceeded`；FAILED 置失败并告警
- [x] 3.5 分摊退出/到期退款仅在退款成功后标记认筹已退

## 4. 验证

- [x] 4.1 `go build ./...`、`go vet ./...`、`go test ./...` 通过
- [x] 4.2 微信退款查询单测（GET 签名 + 状态映射）通过
- [x] 4.3 部署到单机环境，`/readyz` 200，无 ERROR 日志
- [x] 4.4 真实 PG 集成测试复跑 `TestIntegrationP3ExitCriteria`（分摊成团/退款路径；随全量 `./internal/app/...` 一起通过）
- [x] 4.5 真实 PG 集成测试全绿（`./internal/app/...` 20.3s、`./internal/modules/identity/...`），并修复：
  - 成团事件里的认筹人查询走事务（此前用连接池读不到本事务内的最后一笔认筹，导致漏加认筹人）
  - 测试工具 `randPhone` 改用顶层 `rand`（Windows 时钟粒度导致同号，用例互相污染）
  - 后台下架审计断言 action 对齐 `content:takedown`
