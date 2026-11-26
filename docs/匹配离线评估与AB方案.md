# 匹配离线评估与 A/B 方案

日期：2026-11-26  
配套：`internal/modules/discovery/internal/domain/eval.go`

## 一、目标

当前线上只有 24h 曝光/点击/CTR，无法回答：

- 排序是否比上一版更好？
- 人/企业/内容的覆盖是否健康？
- 新权重是否只提升了头部内容？

本方案定义离线评估、在线 A/B 与回归门禁。

## 二、数据来源

| 数据 | 来源 | 用途 |
|---|---|---|
| 曝光 | `dsc_exposure` | 分母、位置偏差校正 |
| 点击 | `dsc_click` | 点击标签 |
| 联系/收藏/关注 | `bff` 行为日志 | 强反馈 |
| 人工标注 | 运营抽样 | NDCG 相关性 |
| 候选/排序结果 | 排序快照 | 离线回放 |

## 三、离线指标

已实现纯函数：

```go
NDCGAtK(ranked, relevant, k)
RecallAtK(ranked, relevant, k)
ABBucket(userID, salt)
```

建议：

- NDCG@10
- Recall@20
- 类型覆盖率（user/org/content）
- 多样性 HHI
- 重复曝光率
- 自推荐率

相关性定义：

```text
3 = 联系/收藏
2 = 点击并停留
1 = 曝光后点击
0 = 仅曝光
```

## 四、离线回放

1. 从 `dsc_exposure` 按天导出 `(user_id, doc_ref, position, request_id)`。
2. 从 `dsc_click` 导出点击。
3. 对每个用户重建当日候选池与排序输入。
4. 用当前模型与新模型分别排序。
5. 计算 NDCG/Recall/覆盖率/HHI。
6. 与基线比较，输出差异报告。

## 五、A/B 分桶

使用：

```go
ABBucket(userID, "match-v2")
```

稳定分桶：

```text
0-49   对照组（当前权重）
50-99  实验组（新权重）
```

配置建议：

- `discovery.ab.experiment`：实验名
- `discovery.ab.enabled`：开关
- `discovery.ab.ratio`：实验组比例
- 排序结果写入 `bucket` 与 `model_version`

## 六、上线门禁

- NDCG@10 不低于基线
- Recall@20 不低于基线 95%
- 重复曝光率 <2%
- 自推荐率 =0
- 类型覆盖率不下降
- 每 PR 排序快照 diff 为 0（预期变更除外）

## 七、当前离线工具

新增 CLI：

```bash
cd apps/server
CATCUBE_DATABASE_URL='postgres://...' \
  go run ./cmd/discovery-eval -days 7 -out report.json
```

输出：

- 总曝光/独立用户/独立对象
- 总点击/CTR
- 按 bucket 的曝光、用户、对象、点击、CTR
- Top 20 对象的曝光/点击

## 八、当前状态

- 指标纯函数与单测已完成
- 曝光/点击数据已落表
- 尚未实现离线回放脚本与在线 bucket 配置
- 建议下一步：先做 7 天曝光/点击导出，跑一次基线报告
