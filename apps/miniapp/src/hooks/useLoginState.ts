import { useEffect, useState } from 'react'
import { useDidShow } from '@tarojs/taro'
import { ensureLogin } from '../services/auth'
import { getAgreed } from '../utils/agreement'
import { getToken, isLoggedOut } from '../utils/token'

/**
 * useLoginState 可响应的登录态。
 *
 * 背景：`Boolean(getToken())` 只在渲染那一刻取值，冷启动/令牌被清掉时页面会固化成
 * "未登录"（详情页显示「去登录」、我的页空白），直到再次切入页面才恢复。
 *
 * 行为：
 * - 首屏同步读本地令牌（有令牌立即视为已登录，不闪）；
 * - 无令牌但已同意协议且未主动退出 → 静默微信登录（settling=true），完成后置 logged=true；
 * - 未同意协议或已主动退出 → 保持未登录，由页面展示登录引导，不自动跳转。
 */
export function useLoginState(): { logged: boolean; settling: boolean } {
  const [logged, setLogged] = useState(() => Boolean(getToken()))
  const [settling, setSettling] = useState(false)

  const restore = () => {
    if (getToken()) {
      setLogged(true)
      setSettling(false)
      return
    }
    if (!getAgreed() || isLoggedOut()) {
      setLogged(false)
      setSettling(false)
      return
    }
    setSettling(true)
    void ensureLogin()
      .then(() => setLogged(Boolean(getToken())))
      .catch(() => setLogged(false))
      .finally(() => setSettling(false))
  }

  // 首次挂载即尝试恢复；页面再次展示（切 Tab/返回）时再校正一次。
  useEffect(() => {
    restore()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  useDidShow(() => restore())

  return { logged, settling }
}
