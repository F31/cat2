# p9-voice-feedback · 任务清单（一期：微信同声传译）

> 前置：ADR-006 已采纳（`docs/adr/ADR-006-voice-asr.md`）；一期口径=零费用、纯前端、服务端只留开关。
>
> 进度（2026-11-16）：组件、反馈页接入、术语表、服务端开关已落代码；隐私指引已由业务侧更新。
> 未完成：插件添加与版本确认（0.2）、真机矩阵（3.1）、类型检查/构建（3.5，本机依赖未安装）。

## 0. 前置（发布阻塞项）

- [ ] 0.1 产品确认一期范围：仅「我的 → 用户反馈」，不扩展到入驻/发布输入框
- [ ] 0.2 小程序后台添加「微信同声传译」插件（provider `wx069ba97219f66d99`），记录可用版本并写入 `app.config.ts`
- [x] 0.3 微信后台《用户隐私保护指引》声明「麦克风」（用途：语音转文字填入反馈，不保存录音），截图存 `docs/security/`
- [ ] 0.4 确认插件要求的最低基础库版本，定下 `SDKVersion` 判断阈值

## 1. 服务端开关（仅灰度/回滚）

- [x] 1.1 `internal/kernel/featureflag/featureflag.go` 的 `Known` 增加 `{Key:"ai.voice", Label:"反馈语音输入"}`
- [x] 1.2 `internal/modules/ai/contract/facade.go` 增加 `FlagVoice = "ai.voice"`；`module.go` 的 `handleFeatures` 返回其评估结果
- [ ] 1.3 集成测试：`/api/mp/v1/ai/features` 默认不含未开启的 `ai.voice`，白名单开启后为 true

## 2. 小程序接入

- [ ] 2.1 `apps/miniapp/src/app.config.ts` 声明 `plugins.WechatSI`；若 `AppConfig` 类型缺 `plugins`，补 `src/types/app-config.d.ts`
- [x] 2.2 声明 `requirePlugin` 全局类型（`src/types/wechatsi.d.ts`），不把 `any` 扩散到业务代码
- [x] 2.3 新建 `src/components/VoiceInput.tsx`：麦克风按钮、按住 ≥300ms 起录、上滑 60px 取消、60s 自动结束、计时浮层
- [x] 2.4 识别接线：`getRecordRecognitionManager()`，`onRecognize` 实时灰字、`onStop` 取最终 `result`、`onError` 分类；松手后 1.5s 无回调判失败
- [x] 2.5 权限链路：`getSetting` → `authorize(scope.record)` → 拒绝时 `showModal` + `openSetting`
- [x] 2.6 首次使用说明（不保存录音）+ `storage` 标记；说明文案集中为常量
- [x] 2.7 中断处理：`onHide`、`onInterruptionBegin` 停止并丢弃本次录音
- [x] 2.8 接入 `src/pages/feedback/index.tsx`：`ai.voice` 开启才渲染；维护 `Textarea` 光标；插入光标处/追加；1000 字截断提示；5s「撤销」
- [x] 2.9 `app.css` 增加 `.voice-btn`/`.voice-tip`/`.voice-overlay`/`.voice-wave`，适配 `fs-medium`/`fs-large`
- [x] 2.10 `src/utils/voice-terms.ts` 同音词替换表（≤20 条，高置信），插入前执行
- [ ] 2.11 （可选）埋点：`api-client` 补 `reportTelemetry` + `services/telemetry.ts`，上报 `voice_start/done/fail`（不含文本）

## 3. 测试

- [ ] 3.1 真机矩阵：iOS/Android × 授权/拒绝/静音/飞行模式/弱网/60s 上限/录音中切后台/上滑取消，记录机型+微信版本
- [ ] 3.2 回退路径：模拟 `requirePlugin` 抛错、基础库过低 → 入口隐藏且页面无报错
- [ ] 3.3 回归：`ai.voice` 关闭时反馈页与提交链路与今日一致；`ops` 反馈集成测试全绿
- [ ] 3.4 抓包确认：语音流程不产生任何本项目后端请求
- [ ] 3.5 `pnpm --filter @catcube/miniapp typecheck && build:weapp` 通过

## 4. 发布

- [ ] 4.1 提审（新增插件声明属配置变更，需随版本审核）
- [ ] 4.2 S0 全量发版但开关关闭，确认入口不可见、无报错
- [ ] 4.3 S1 白名单 5 个内部账号，观察 3 天（使用率/空结果率/失败率/编辑率）
- [ ] 4.4 S2 10% → 50% → 100%，每档 ≥2 天；编辑率 > 40% 触发二期评估
- [ ] 4.5 回滚演练：关 `ai.voice`，确认 1 分钟内入口消失、无需发版

## 5. 二期预留（不阻塞本次发布）

- [ ] 5.1 `VoiceInput` 对外只暴露 `onText`，识别引擎内部可替换（为切服务端留口）
- [ ] 5.2 `ports.ASR` 保持现状，不在本次改动
- [ ] 5.3 二期触发条件与方案摘要记录在 `design.md` §11，季度复盘一次
