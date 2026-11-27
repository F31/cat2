import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { ensureLogin } from '../services/auth'
import { getAgreed } from '../utils/agreement'
import { getToken } from '../utils/token'

// useAuthGate 受保护 Tab 的同步首屏门禁：未登录时不渲染业务内容，
// 避免先闪一下页面再跳登录；已同意协议的存量用户仍静默登录。
export function useAuthGate(): boolean {
  const [ready, setReady] = useState(() => Boolean(getToken()))

  useDidShow(() => {
    if (getToken()) {
      setReady(true)
      return
    }
    setReady(false)
    if (getAgreed()) {
      void ensureLogin()
        .then(() => setReady(true))
        .catch(() => undefined)
      return
    }
    void Taro.navigateTo({ url: '/pages/auth/enter' }).catch(() => undefined)
  })

  return ready
}
