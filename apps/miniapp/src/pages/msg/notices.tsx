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
    // "有人关注了你"：点通知直接进对方名片（正文已写明姓名+脱敏手机号），
    // 能否看完整联系方式仍由名片页的实名/会员规则决定
    if (ref.startsWith('user:') || ref.startsWith('org:')) {
      void Taro.navigateTo({ url: `/pages/card/index?ref=${encodeURIComponent(ref)}` })
      return
    }
    setSelected(n)
  }

  const openRef = (n: Notice) => {
    const ref = n.ref || ''
    if (ref.startsWith('circle:')) {
      Taro.navigateTo({ url: `/pages/circle/detail?id=${ref.slice(7)}` })
    } else if (ref.startsWith('cube:')) {
      Taro.navigateTo({ url: `/pages/cube/detail?id=${ref.slice(5)}` })
    } else if (ref.startsWith('user:') || ref.startsWith('org:')) {
      // "有人关注了你"等：直接打开对方名片（能否看联系方式仍由名片页的会员/实名规则决定）
      Taro.navigateTo({ url: `/pages/card/index?ref=${encodeURIComponent(ref)}` })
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
        <View className="notice-list">
          {items.map((n) => (
            <View
              key={n.id}
              className={`notice-card ${!n.is_read ? 'notice-card--unread' : ''}`}
              onClick={() => void open(n)}
            >
              <View className="notice-card__head">
                <Text className={`notice-card__badge ${!n.is_read ? 'notice-card__badge--unread' : ''}`}>
                  {!n.is_read ? '未读' : '已读'}
                </Text>
                <Text className="notice-card__time">{n.created_at?.slice(0, 16).replace('T', ' ')}</Text>
              </View>
              <Text className="notice-card__title">{n.title}</Text>
              <Text className="notice-card__body">{n.content}</Text>
              <View className="notice-card__foot">
                <Text className="notice-card__more">查看详情</Text>
                <Text className="notice-card__arrow">›</Text>
              </View>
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
              selected.ref?.startsWith('user:') ||
              selected.ref?.startsWith('org:') ||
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
