# miniapp 增量规格（p9-voice-feedback · 一期）

## ADDED Requirements

### Requirement: 入口可见性

反馈页「问题描述」SHALL 仅在三项同时满足时展示「按住说话」按钮：`ai.voice` 对当前用户开启、微信同声传译插件可加载、基础库版本满足插件要求；任一不满足 SHALL NOT 渲染入口，且 SHALL NOT 影响手动输入与提交。

#### Scenario: 开关关闭
- **WHEN** `/ai/features` 返回的 `ai.voice` 为 false
- **THEN** 页面无麦克风按钮，输入框与提交按钮行为与今日一致

#### Scenario: 插件不可用
- **WHEN** 插件未在小程序后台添加，或 `requirePlugin('WechatSI')` 抛错
- **THEN** 入口不渲染，页面不弹错误提示，控制台记录一条告警

### Requirement: 录音交互

按住按钮 SHALL 在 ≥300ms 后开始录音，松手结束；录音期间 SHALL 展示计时与实时识别文本；上滑超过 60px 松开 SHALL 取消本次录音；达到 60s SHALL 自动结束；页面隐藏或系统中断 SHALL 停止并丢弃。

#### Scenario: 上滑取消
- **WHEN** 录音中手指上滑超过 60px 后松开
- **THEN** 本次录音被丢弃，结果面板关闭，输入框内容不变

#### Scenario: 达到时长上限
- **WHEN** 录音持续到 60s
- **THEN** 自动结束录音并等待最终结果，不要求用户松手

#### Scenario: 录音中切后台
- **WHEN** 录音过程中触发 `onHide` 或 `onInterruptionBegin`
- **THEN** 立即停止并丢弃本次录音，提示「录音已取消」

### Requirement: 权限引导

首次录音前 SHALL 检查 `scope.record`；未授权 SHALL 发起授权；拒绝后 SHALL 提供「去设置」引导（`openSetting`），且 SHALL NOT 阻塞手动输入。

#### Scenario: 拒绝授权
- **WHEN** 用户在授权弹窗选择拒绝
- **THEN** 弹出说明并提供「去设置」入口；关闭后仍可正常手动填写并提交

### Requirement: 结果插入与编辑

转写文本 SHALL 插入当前光标处（无光标信息时追加到末尾）；用户 SHALL 可继续编辑；插入后 SHALL 提供 5s 内「撤销」；总长度超过 1000 字 SHALL 截断并提示；SHALL NOT 自动提交。

#### Scenario: 光标处插入
- **WHEN** 输入框已有文本且光标在中间，转写返回「钣金件交期太长」
- **THEN** 文本插入光标处，其余原文不变，5s 内可点「撤销」恢复插入前内容

#### Scenario: 超长截断
- **WHEN** 原文 950 字，转写结果 300 字
- **THEN** 仅插入 50 字并提示「已达 1000 字上限」，不覆盖原文

### Requirement: 失败可恢复

静音、断网、识别超时、插件报错 SHALL 给出对应提示，SHALL 保留已输入内容，SHALL 允许直接重录；SHALL NOT 因语音失败阻塞反馈提交。

#### Scenario: 静音
- **WHEN** 录音 3s 内无有效语音，最终结果为空
- **THEN** 提示「没听清，请再说一次」，输入框内容不变

#### Scenario: 断网
- **WHEN** 录音结束但识别因网络失败或 1.5s 内无回调
- **THEN** 提示「网络不稳定，语音识别失败」，可点击重录

### Requirement: 隐私与无后端请求

语音识别 SHALL 在小程序端完成；系统 SHALL NOT 将录音上传至本项目服务端、SHALL NOT 保存录音文件；首次使用 SHALL 告知「不保存录音」。

#### Scenario: 无服务端请求
- **WHEN** 完成一次录音转写并提交反馈
- **THEN** 抓包只见既有的 `/api/mp/v1/feedback` 与页面加载接口，无新增转写请求

#### Scenario: 不保存录音
- **WHEN** 转写完成
- **THEN** 应用不读写文件系统长期目录，临时文件交由微信管理
