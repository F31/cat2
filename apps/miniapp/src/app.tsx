import { Component, PropsWithChildren } from 'react'
import Taro from '@tarojs/taro'
import { api, setUnauthorizedHandler } from './services/request'
import { ensureLogin } from './services/auth'
import { getToken } from './utils/token'
import './app.css'

// 小程序 App 入口：记录最近一次运行错误，并维护消息 Tab 未读角标。
let badgeTimer: any = null

const refreshBadge = async () => {
  if (!getToken()) return
  try {
    const [sessions, notices] = await Promise.all([api.sessionUnread(), api.listNotices(false, 1)])
    const total = (sessions.unread || 0) + (notices.unread || 0)
    if (total > 0) {
      await Taro.setTabBarBadge({ index: 3, text: total > 99 ? '99+' : String(total) })
    } else {
      await Taro.removeTabBarBadge({ index: 3 })
    }
  } catch {
    /* 未登录/网络异常时静默 */
  }
}

const startBadgePolling = () => {
  if (badgeTimer) return
  void refreshBadge()
  badgeTimer = setInterval(() => void refreshBadge(), 30000)
}

const stopBadgePolling = () => {
  if (badgeTimer) {
    clearInterval(badgeTimer)
    badgeTimer = null
  }
}

class App extends Component<PropsWithChildren> {
  componentDidMount() {
    // 令牌失效后自动补一次静默登录（限频，避免 401 风暴时反复登录）
    let lastRecover = 0
    setUnauthorizedHandler(() => {
      const now = Date.now()
      if (now - lastRecover < 30000) return
      lastRecover = now
      void ensureLogin()
        .then(() => void refreshBadge())
        .catch(() => undefined)
    })
    Taro.onError((err) => {
      try {
        Taro.setStorageSync('last_error', String(err).slice(0, 500))
      } catch {
        /* ignore */
      }
    })
    Taro.onUnhandledRejection((res) => {
      try {
        Taro.setStorageSync('last_error', String(res?.reason ?? res).slice(0, 500))
      } catch {
        /* ignore */
      }
    })
    startBadgePolling()
  }

  componentDidShow() {
    startBadgePolling()
  }

  componentDidHide() {
    stopBadgePolling()
  }

  componentWillUnmount() {
    stopBadgePolling()
  }

  render() {
    return this.props.children
  }
}

export default App
