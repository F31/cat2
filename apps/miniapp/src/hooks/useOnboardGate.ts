import { useCallback, useEffect, useRef, useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { onboardedState } from '../services/onboardGate'

export type OnboardGateState = 'loading' | 'ok' | 'need' | 'error'

// 页面级入驻门槛：未确认已入驻时不渲染业务内容。
// 未入驻 → 弹提示框；无论用户点「去入驻」还是「先逛逛」，都离开本页，避免“关掉提示框还能继续操作”。
export function useOnboardGate(active: boolean, feature: string): { state: OnboardGateState; recheck: () => void } {
  const [state, setState] = useState<OnboardGateState>('loading')
  const busy = useRef(false)
  const prevActive = useRef(active)

  const check = useCallback(async () => {
    if (!active || busy.current) return
    busy.current = true
    try {
      setState((cur) => (cur === 'ok' ? cur : 'loading'))
      const ok = await onboardedState()
      if (ok === null) {
        setState('error')
        return
      }
      if (!ok) {
        setState('need')
        const r = await Taro.showModal({
          title: '请先完成入驻',
          content: `使用${feature}前需要先完成入驻（个人 或 企业/机构）。`,
          confirmText: '去入驻',
          cancelText: '先逛逛',
        })
        if (r.confirm) {
          void Taro.navigateTo({ url: '/pages/onboarding/index' })
        } else {
          void Taro.switchTab({ url: '/pages/discover/index' })
        }
        return
      }
      setState('ok')
    } finally {
      busy.current = false
    }
  }, [active, feature])

  useDidShow(() => {
    void check()
  })

  useEffect(() => {
    if (active && !prevActive.current) void check()
    prevActive.current = active
  }, [active, check])

  return { state, recheck: () => void check() }
}
