import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import type { Notice } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'

// 系统通知：入圈审核、猫立方成员/任务/报备、分摊成团等。
export default function Notices() {
  const [items, setItems] = useState<Notice[]>([])
  const [unread, setUnread] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [selected, setSelected] = useState<Notice | null>(null)

  const load = async () => {
    setLoading(true)
    setError(false)
    try {
      await ensureLogin()
      const res = await api.listNotices(false, 50)
      setItems(res.items ?? [])
      setUnread(res.unread ?? 0)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load()
  })

  const open = async (n: Notice) => {
    if (!n.is_read) {
      try {
        await api.readNotice(n.id)
        setItems((prev) => prev.map((x) => (x.id === n.id ? { ...x, is_read: true } : x)))
        setUnread((v) => Math.max(0, v - 1))
      } catch {
        /* 忽略 */
      }
    }
    const ref = n.ref || ''
    setSelected(n)
    if (ref.startsWith('circle:') || ref.startsWith('cube:')) {
      // 详情弹窗里提供跳转按钮，不直接离开列表
    }
  }

  const openRef = (n: Notice) => {
    const ref = n.ref || ''
    if (ref.startsWith('circle:')) {
      Taro.navigateTo({ url: `/pages/circle/detail?id=${ref.slice(7)}` })
    } else if (ref.startsWith('cube:')) {
      Taro.navigateTo({ url: `/pages/cube/detail?id=${ref.slice(5)}` })
    } else if (ref.startsWith('session:')) {
      Taro.navigateTo({
        url: `/pages/msg/chat?session=${encodeURIComponent(ref.slice(8))}&peer=${encodeURIComponent('新消息')}`,
      })
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <Text className="form-field__label">未读 {unread} 条</Text>
      <StateView loading={loading} error={error} empty={items.length === 0} emptyText="暂无通知" onRetry={() => void load()}>
        <View className="menu">
          {items.map((n) => (
            <View key={n.id} className={`menu__item notice-row ${!n.is_read ? 'notice-row--unread' : ''}`} onClick={() => void open(n)}>
              <View className="menu__row">
                <View className="notice-row__title-wrap">
                  <View className="notice-dot" />
                  <Text className="notice-row__title">{n.title}</Text>
                </View>
                {!n.is_read ? <Text className="notice-unread">未读</Text> : null}
              </View>
              <Text className="notice-row__preview">{n.content}</Text>
              <Text className="form-field__label">{n.created_at?.slice(0, 16).replace('T', ' ')}</Text>
            </View>
          ))}
        </View>
      </StateView>

      {selected ? (
        <View className="auth-mask" onClick={() => setSelected(null)}>
          <View className="auth-modal notice-modal" onClick={(e) => e.stopPropagation()}>
            <Text className="auth-modal__title">{selected.title}</Text>
            <Text className="form-field__label">
              {selected.created_at?.slice(0, 16).replace('T', ' ')}
            </Text>
            <Text className="notice-modal__content">{selected.content}</Text>
            <View className="auth-modal__actions">
              {selected.ref?.startsWith('circle:') ||
              selected.ref?.startsWith('cube:') ||
              selected.ref?.startsWith('session:') ? (
                <Button className="btn-primary auth-modal__btn" onClick={() => openRef(selected)}>
                  查看相关
                </Button>
              ) : null}
              <Button className="btn-secondary auth-modal__btn" onClick={() => setSelected(null)}>
                关闭
              </Button>
            </View>
          </View>
        </View>
      ) : null}
    </View>
  )
}
