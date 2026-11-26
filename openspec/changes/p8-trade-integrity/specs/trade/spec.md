# trade 分摊成团与退款（p8 增量）

## ADDED Requirements

### Requirement: 成团事件 SHALL 携带全部认筹人

`trade.ApportionFormed.v1` 的载荷 SHALL 包含 `pledger_ids`，列出该分摊组全部已支付认筹人，供下游履约使用。

#### Scenario: 最后一笔认筹支付成功

- **WHEN** 分摊组第 N 笔认筹支付成功并触达成团
- **THEN** 发布的 `trade.ApportionFormed.v1` 中 `pledger_ids` 包含全部 N 个认筹人（去重）

#### Scenario: 旧事件缺失认筹人字段

- **WHEN** 消费方收到不含 `pledger_ids` 的历史事件
- **THEN** 仍按快照成员完成履约，不报错

### Requirement: 成团后认筹人 SHALL 获得共建成员身份

`cube` 消费成团事件时 SHALL 将「快照成员 + 认筹人 + 发起人」写入立方成员，且不得降低已有成员的角色。

#### Scenario: 认筹人是新用户

- **WHEN** 认筹人此前不是立方成员
- **THEN** 以共建成员（role=4）身份加入

#### Scenario: 认筹人是猫王或猫蜜

- **WHEN** 认筹人已是立方所有者或管理员
- **THEN** 保持原角色不变，不覆盖为共建成员

### Requirement: 退款 SHALL 以供应商最终态为准

退款申请被供应商受理 SHALL NOT 直接视为成功；只有查询结果为 `SUCCESS` 时才置成功并发布 `RefundSucceeded`。

#### Scenario: 微信退款仍在处理中

- **WHEN** 退款申请返回受理成功、查询状态为 `PROCESSING`
- **THEN** 退款单保持「处理中」（status=0），不发布成功事件，由 `trade.refund_sync` 兜底

#### Scenario: 退款最终成功

- **WHEN** 查询返回 `SUCCESS`
- **THEN** 退款单置成功（status=1）并发布 `RefundSucceeded`

#### Scenario: 退款被关闭或异常

- **WHEN** 查询返回 `CLOSED` 或 `ABNORMAL`
- **THEN** 退款单置失败（status=2）并记录告警日志

### Requirement: 未成团退款 SHALL 全部成功后才终结分摊组

到期未成团的分摊组 SHALL 在全部认筹退款成功后，才置为「已终结」并发布 `ApportionFailed.v1`；任一退款失败或处理中 SHALL 保持进行中并重试。

#### Scenario: 一笔退款持续失败

- **WHEN** 某笔退款调用持续失败
- **THEN** 分摊组保持进行中，下一轮调度继续重试（幂等键不变，避免重复退款）

#### Scenario: 全部退款完成

- **WHEN** 所有认筹均已退款成功
- **THEN** 分摊组置「已终结」并发布 `ApportionFailed.v1`
