import { fontClass } from '../../services/font'
import { useCallback, useEffect, useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { requireOnboarded } from '../../services/onboardGate'
import { View, Text } from '@tarojs/components'
import type { Session } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { consumeAuthBack } from '../../utils/authBack'
import { getToken } from '../../utils/token'
import CursorList from '../../components/CursorList'
import StateView from '../../components/StateView'
import SubscribeAsk from '../../components/SubscribeAsk'
import NavBar from '../../components/NavBar'
import LoginGate from '../../components/LoginGate'
import { askSubscribe } from '../../services/subscribe'
import { useAuthGate } from '../../hooks/useAuthGate'

function formatSessionTime(value?: string | null): string {
  if (!value) return ''
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return ''
  const now = new Date()
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate()
  if (sameDay) {
    return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  }
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

// 消息 Tab：系统通知置顶 + 单聊/群聊会话列表；展示最后消息与时间，并同步 Tab 未读角标。
function readState(s: Session): string {
  if (s.last_from_me) {
    if (s.kind === 2) return '已发送'
    return s.peer_read ? '对方已读' : '对方未读'
  }
  return s.unread > 0 ? '未读' : '已读'
}

export default function Messages() {
  const authed = useAuthGate()
  const [refreshKey, setRefreshKey] = useState(0)
  const [noticeUnread, setNoticeUnread] = useState(0)
  const [noticeLatestAt, setNoticeLatestAt] = useState('')
  const [sessionUnread, setSessionUnread] = useState(0)
  const [showSubscribe, setShowSubscribe] = useState(true)

  const load = useCallback(async (_cursor: string | null) => {
    await ensureLogin()
    const res = await api.listSessions()
    const items = res.items ?? []
    setSessionUnread(items.reduce((sum, s) => sum + (s.unread || 0), 0))
    return { items, next_cursor: null as string | null }
  }, [])

  useEffect(() => {
    const total = noticeUnread + sessionUnread
    if (total > 0) {
      void Taro.setTabBarBadge({ index: 3, text: total > 99 ? '99+' : String(total) }).catch(() => undefined)
    } else {
      void Taro.removeTabBarBadge({ index: 3 }).catch(() => undefined)
    }
  }, [noticeUnread, sessionUnread])

  useDidShow(() => {
    consumeAuthBack()
    void requireOnboarded()
    if (!getToken()) return
    setRefreshKey((k) => k + 1)
    void ensureLogin()
      .then(() => api.listNotices(false, 1))
      .then((r) => {
        setNoticeUnread(r.unread ?? 0)
        setNoticeLatestAt(r.items?.[0]?.created_at ?? '')
      })
      .catch(() => {
        setNoticeUnread(0)
        setNoticeLatestAt('')
      })
  })

  const openChat = (s: Session) => {
    const title = s.title || s.peer?.title || `用户 ${s.peer?.user_id ?? ''}`
    void Taro.navigateTo({
      url: `/pages/msg/chat?session=${encodeURIComponent(s.id)}&peer=${encodeURIComponent(title)}`,
    })
  }

  if (!authed) {
    return <LoginGate title="消息" description="登录后查看系统通知、单聊与群聊消息。" />
  }

  return (
    <>
      <NavBar title="消息" />
      <View className={`page ${fontClass()}`}>
      <SubscribeAsk
        visible={showSubscribe}
        text="开启微信消息提醒，收到私信或系统通知时可在微信服务通知中查看"
        actionText="开启"
        onAction={() => {
          setShowSubscribe(false)
          void askSubscribe()
        }}
      />
      <View className="session-item" onClick={() => Taro.navigateTo({ url: '/pages/msg/notices' })}>
        <View className="session-item__avatar session-item__avatar--system">通</View>
        <View className="session-item__main">
          <Text className="session-item__title">系统通知</Text>
          <Text className="session-item__sub">入圈审核、任务报备、分摊结果等</Text>
        </View>
        <View className="session-item__meta">
          <Text className={`session-item__read ${noticeUnread > 0 ? 'session-item__read--unread' : ''}`}>
            {noticeUnread > 0 ? '未读' : '已读'}
          </Text>
          <Text className="session-item__time">{formatSessionTime(noticeLatestAt)}</Text>
          {noticeUnread > 0 ? <Text className="badge">{noticeUnread}</Text> : null}
        </View>
      </View>

      <CursorList<Session>
        refreshKey={refreshKey}
        load={load}
        keyOf={(s) => s.id}
        emptyText="暂无消息"
        renderItem={(s) => {
          const name = s.title || s.peer?.title || `用户 ${s.peer?.user_id ?? ''}`
          return (
            <View className="session-item session-list__row" onClick={() => openChat(s)}>
              <View className={`session-item__avatar ${s.kind === 2 ? 'session-item__avatar--group' : ''}`}>
                {name.slice(0, 1)}
              </View>
              <View className="session-item__main">
                <Text className="session-item__title">{name}</Text>
                <Text className="session-item__preview">{s.last_preview || '暂无消息'}</Text>
              </View>
              <View className="session-item__meta">
                <Text
                  className={`session-item__read ${
                    (s.last_from_me && s.kind === 1 && !s.peer_read) || (!s.last_from_me && s.unread > 0)
                      ? 'session-item__read--unread'
                      : ''
                  }`}
                >
                  {readState(s)}
                </Text>
                <Text className="session-item__time">{formatSessionTime(s.last_message_at)}</Text>
                {s.unread > 0 ? <Text className="badge">{s.unread}</Text> : null}
              </View>
            </View>
          )
        }}
      />
      </View>
    </>
  )
}
