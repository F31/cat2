// 微信「同声传译」插件的最小类型声明（仅覆盖本期用到的录音识别 API）。
// 插件需在小程序后台添加，并在 app.config.ts 的 plugins 中声明后才会注入 requirePlugin。

interface WechatSIRecognizeResult {
  result?: string
  tempFilePath?: string
  duration?: number
}

interface WechatSIRecordManager {
  start(options: { duration: number; lang: string }): void
  stop(): void
  onStart?: () => void
  onRecognize?: (res: WechatSIRecognizeResult) => void
  onStop?: (res: WechatSIRecognizeResult) => void
  onError?: (res: { retcode?: number; msg?: string }) => void
}

interface WechatSIPlugin {
  getRecordRecognitionManager(): WechatSIRecordManager
}

declare function requirePlugin(name: 'WechatSI'): WechatSIPlugin
