# ai 增量规格（p9-voice-feedback）

## 本期无变更

一期采用微信同声传译插件在小程序端完成识别（见 `docs/adr/ADR-006-voice-asr.md`），`ai` 模块只增加一个 `ai.voice` 开关的读取与下发（`/api/mp/v1/ai/features`），不新增接口、表结构或错误码，因此本能力**无行为规格增量**。

服务端语音转写（`POST /api/mp/v1/ai/transcriptions`、`ports.ASR` 扩展、`030005`/`030006`、`ai_call_log` 扩列）属二期方案，要点见 `openspec/changes/p9-voice-feedback/design.md` 附录；届时另开变更并补 `## ADDED Requirements`。
