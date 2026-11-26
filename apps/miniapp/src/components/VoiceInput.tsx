import { useCallback, useEffect, useRef, useState } from 'react'
import Taro, { useDidHide } from '@tarojs/taro'
import { View, Text } from '@tarojs/components'
import { aiFeatures, AI_VOICE } from '../services/ai'
import { applyTermFixes } from '../utils/voice-terms'

// 语音输入（一期：微信同声传译插件，识别在端内完成，不经过本项目服务端）。
// 交互：按住 ≥300ms 起录、松手结束、上滑 60px 取消、60s 自动结束；失败一律降级为手动输入。
const PLUGIN_NAME = 'WechatSI'
const LONG_PRESS_MS = 300
const CANCEL_DISTANCE = 60
const MAX_SECONDS = 60
const FINAL_TIMEOUT_MS = 1500
const TIP_STORAGE_KEY = 'feedback.voice.tip.seen'

type Phase = 'idle' | 'requesting' | 'recording' | 'finishing'

export interface VoiceInputProps {
  /** 识别出最终文本时回调（已做术语纠正，未做长度截断）。 */
  onText: (text: string) => void
  disabled?: boolean
}

function formatSeconds(total: number): string {
  const m = Math.floor(total / 60)
  const s = total % 60
  return `${m < 10 ? '0' : ''}${m}:${s < 10 ? '0' : ''}${s}`
}

export default function VoiceInput({ onText, disabled }: VoiceInputProps) {
  const [visible, setVisible] = useState(false)
  const [phase, setPhase] = useState<Phase>('idle')
  const [seconds, setSeconds] = useState(0)
  const [partial, setPartial] = useState('')
  const [cancelArmed, setCancelArmed] = useState(false)

  const phaseRef = useRef<Phase>('idle')
  const managerRef = useRef<WechatSIRecordManager | null>(null)
  const onTextRef = useRef(onText)
  const pressTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const finalTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const tickTimer = useRef<ReturnType<typeof setInterval> | null>(null)
  const startY = useRef(0)
  const pressed = useRef(false)
  const cancelled = useRef(false)
  // 触摸移动是高频事件，松手判定读 ref，避免 setState 未及时刷新导致的误判
  const cancelArmedRef = useRef(false)
  // 一次录音只结算一次：超时失败后插件迟到的 onStop 不能再次插入文本
  const settled = useRef(true)

  useEffect(() => {
    onTextRef.current = onText
  }, [onText])

  const setPhaseSafe = useCallback((next: Phase) => {
    phaseRef.current = next
    setPhase(next)
  }, [])

  const clearTimers = useCallback(() => {
    if (pressTimer.current) {
      clearTimeout(pressTimer.current)
      pressTimer.current = null
    }
    if (finalTimer.current) {
      clearTimeout(finalTimer.current)
      finalTimer.current = null
    }
    if (tickTimer.current) {
      clearInterval(tickTimer.current)
      tickTimer.current = null
    }
  }, [])

  const resetUi = useCallback(() => {
    setPhaseSafe('idle')
    setSeconds(0)
    setPartial('')
    setCancelArmed(false)
    cancelArmedRef.current = false
  }, [setPhaseSafe])

  const finish = useCallback(
    (res?: WechatSIRecognizeResult) => {
      if (settled.current) return
      settled.current = true
      clearTimers()
      const wasCancelled = cancelled.current
      cancelled.current = false
      const text = (res && res.result ? res.result : '').trim()
      resetUi()
      if (wasCancelled) {
        Taro.showToast({ title: '已取消', icon: 'none' })
        return
      }
      if (!text) {
        Taro.showToast({ title: '没听清，请再说一次', icon: 'none' })
        return
      }
      onTextRef.current(applyTermFixes(text))
    },
    [clearTimers, resetUi],
  )

  const fail = useCallback(
    (res?: { msg?: string }) => {
      if (settled.current) return
      settled.current = true
      clearTimers()
      cancelled.current = false
      resetUi()
      const message = (res && res.msg) || ''
      const network = /网络|超时|timeout|network/i.test(message)
      Taro.showToast({
        title: network ? '网络不稳定，语音识别失败' : '语音识别失败，请重试',
        icon: 'none',
      })
    },
    [clearTimers, resetUi],
  )

  useEffect(() => {
    let alive = true
    void aiFeatures()
      .then((features) => {
        if (alive) setVisible(!!features[AI_VOICE])
      })
      .catch(() => {
        if (alive) setVisible(false)
      })
    try {
      const plugin = requirePlugin(PLUGIN_NAME)
      const manager = plugin.getRecordRecognitionManager()
      manager.onRecognize = (res) => {
        if (alive) setPartial((res && res.result) || '')
      }
      manager.onStop = (res) => {
        if (alive) finish(res)
      }
      manager.onError = (res) => {
        if (alive) fail(res)
      }
      managerRef.current = manager
    } catch {
      // 插件未在后台添加 / 未在 app.config 声明：入口不渲染，页面其它功能不受影响
      setVisible(false)
    }
    return () => {
      alive = false
      clearTimers()
      try {
        managerRef.current?.stop()
      } catch {
        // 未在录音时 stop 会抛错，忽略
      }
    }
  }, [clearTimers, fail, finish])

  useDidHide(() => {
    pressed.current = false
    if (phaseRef.current === 'recording' || phaseRef.current === 'finishing') {
      cancelled.current = true
      try {
        managerRef.current?.stop()
      } catch {
        // ignore
      }
    }
  })

  const showTipIfNeeded = async () => {
    if (Taro.getStorageSync(TIP_STORAGE_KEY)) return
    const res = await Taro.showModal({
      title: '语音输入',
      content: '语音只用于转成文字填入反馈内容，不会保存录音。',
      confirmText: '知道了',
      showCancel: false,
    })
    if (res.confirm) Taro.setStorageSync(TIP_STORAGE_KEY, 1)
  }

  const begin = async () => {
    if (disabled || phaseRef.current !== 'idle') return
    setPhaseSafe('requesting')
    try {
      const setting = await Taro.getSetting()
      let granted = setting.authSetting['scope.record']
      if (granted === undefined) {
        try {
          await Taro.authorize({ scope: 'scope.record' })
          granted = true
        } catch {
          granted = false
        }
      }
      if (!granted) {
        resetUi()
        const res = await Taro.showModal({
          title: '需要麦克风权限',
          content: '开启后可把语音转成文字填入反馈内容；我们不会保存录音。',
          confirmText: '去设置',
          cancelText: '取消',
        })
        if (res.confirm) {
          try {
            await Taro.openSetting()
          } catch {
            // ignore
          }
        }
        return
      }
    } catch {
      resetUi()
      return
    }

    // 授权弹窗/系统弹窗期间用户可能已松手
    if (!pressed.current) {
      resetUi()
      Taro.showToast({ title: '请重新按住说话', icon: 'none' })
      return
    }

    const manager = managerRef.current
    if (!manager) {
      resetUi()
      Taro.showToast({ title: '语音暂不可用，请手动输入', icon: 'none' })
      return
    }

    cancelled.current = false
    cancelArmedRef.current = false
    settled.current = false
    setPartial('')
    setSeconds(0)
    setCancelArmed(false)
    setPhaseSafe('recording')
    try {
      manager.start({ duration: MAX_SECONDS * 1000, lang: 'zh_CN' })
    } catch {
      fail()
      return
    }
    tickTimer.current = setInterval(() => {
      setSeconds((prev) => Math.min(prev + 1, MAX_SECONDS))
    }, 1000)
  }

  const stopRecording = (discard: boolean) => {
    if (discard) cancelled.current = true
    setPhaseSafe('finishing')
    try {
      managerRef.current?.stop()
    } catch {
      // 插件可能已自动停止（60s 到点）：不判失败，等 onStop，超时再兜底
    }
    finalTimer.current = setTimeout(() => {
      fail({ msg: 'timeout' })
    }, FINAL_TIMEOUT_MS)
  }

function touchY(e: unknown): number | undefined {
  const touches = (e as { touches?: Array<{ clientY?: number }> }).touches
  return touches?.[0]?.clientY
}

  const onTouchStart = (e: unknown) => {
    if (disabled || phaseRef.current !== 'idle') return
    pressed.current = true
    startY.current = touchY(e) ?? 0
    if (pressTimer.current) clearTimeout(pressTimer.current)
    pressTimer.current = setTimeout(() => {
      pressTimer.current = null
      void begin()
    }, LONG_PRESS_MS)
  }

  const onTouchMove = (e: unknown) => {
    if (phaseRef.current !== 'recording') return
    const y = touchY(e) ?? startY.current
    const armed = startY.current - y > CANCEL_DISTANCE
    cancelArmedRef.current = armed
    if (armed !== cancelArmed) setCancelArmed(armed)
  }

  const onTouchEnd = () => {
    pressed.current = false
    if (pressTimer.current) {
      clearTimeout(pressTimer.current)
      pressTimer.current = null
      if (Taro.getStorageSync(TIP_STORAGE_KEY)) {
        Taro.showToast({ title: '按住说话', icon: 'none' })
      } else {
        void showTipIfNeeded()
      }
      return
    }
    if (phaseRef.current === 'recording') stopRecording(cancelArmedRef.current)
  }

  const onTouchCancel = () => {
    pressed.current = false
    if (pressTimer.current) {
      clearTimeout(pressTimer.current)
      pressTimer.current = null
    }
    if (phaseRef.current === 'recording') stopRecording(true)
  }

  if (!visible) return null

  const active = phase === 'recording'

  return (
    <View className="voice-entry">
      <View
        className={`voice-btn ${active ? 'voice-btn--active' : ''} ${disabled ? 'voice-btn--disabled' : ''}`}
        onTouchStart={onTouchStart}
        onTouchMove={onTouchMove}
        onTouchEnd={onTouchEnd}
        onTouchCancel={onTouchCancel}
      >
        <Text className="voice-btn__icon">🎤</Text>
        <Text className="voice-btn__label">{active ? '松开结束' : '按住说话'}</Text>
      </View>

      {phase !== 'idle' ? (
        <View className="voice-overlay">
          <View className={`voice-overlay__card ${cancelArmed ? 'voice-overlay__card--cancel' : ''}`}>
            <Text className="voice-overlay__time">{formatSeconds(seconds)}</Text>
            <Text className="voice-overlay__text">
              {partial || (phase === 'finishing' ? '识别中…' : phase === 'requesting' ? '准备中…' : '正在聆听…')}
            </Text>
            <Text className="voice-overlay__hint">{cancelArmed ? '松开取消' : '松手结束，上滑取消'}</Text>
          </View>
        </View>
      ) : null}
    </View>
  )
}
