# p9-voice-feedback · 用户反馈语音转文字录入

## Why

「我的 → 用户反馈 → 问题描述」目前只能手动输入 5–1000 字。手机端长文本输入成本高，反馈内容又常含企业名、工艺名（钣金、激光切割、注塑、CNC），打字更慢。增加「按住说话 → 转文字 → 可编辑 → 原样提交」能明显降低反馈门槛。

产品口径：**一期不产生按次调用费用、不新开云账号**。因此选用微信官方「同声传译」插件在小程序端完成识别，服务端只做一个开关（灰度/回滚），`ports.ASR` 与服务端转写接口保留到二期（见 `docs/adr/ADR-006-voice-asr.md`）。

## What Changes

- 小程序声明「微信同声传译」插件（`app.config.ts` 的 `plugins`），新增 `VoiceInput` 组件：按住说话、实时出字、上滑取消、60s 自动结束、权限引导、失败降级。
- 接入 `pages/feedback/index.tsx` 的「问题描述」：转写文本插入光标处 / 追加，超 1000 字截断，插入后 5s 可撤销，**不自动提交**；提交链路完全不变。
- 服务端仅两处：`featureflag.Known` 登记 `ai.voice`；`/api/mp/v1/ai/features` 返回该开关（默认关闭，用于白名单/比例灰度与秒级回滚）。
- 质量兜底：≤20 条高置信「同音词 → 术语」替换表（可配置、纯前端），缓解专业词误识；替换只在高置信词对上进行，且用户可编辑。
- 埋点最小集：`voice_start` / `voice_done` / `voice_fail`（时长、字数、错误类型，不含文本），用于算使用率、空结果率、编辑率；若本期不接埋点，则用微信自定义分析兜底。
- 明确不做的：不新增后端转写接口、不开通云 ASR、不存储音频、不新增错误码、不改 `ops_feedback` 表与提交接口。

## Impact

- **capabilities**：`miniapp`（反馈页语音录入与降级）；`ai` 仅开关键登记，无行为变化
- **前端代码**：`apps/miniapp/src/app.config.ts`（plugins）、`src/components/VoiceInput.tsx`（新增）、`src/pages/feedback/index.tsx`、`src/app.css`、可选的 `src/utils/voice-terms.ts`
- **后端代码**：`internal/kernel/featureflag/featureflag.go`（`Known` 加 `ai.voice`）、`internal/modules/ai/module.go`（`handleFeatures` 返回该开关）
- **契约**：无新增接口；`/ai/features` 的返回是 `map[string]bool`，无需改 OpenAPI 与生成代码
- **配置/运维**：小程序后台添加插件并记录版本；《用户隐私保护指引》声明「麦克风」
- **测试**：真机矩阵（iOS/Android × 授权/拒绝/静音/弱网/60s/切后台/插件不可用）、关闭开关回归、插件加载失败回归
- **成本**：0 元（无按次调用、无新增云资源）
