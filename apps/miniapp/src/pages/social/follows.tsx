import { fontClass } from '../../services/font'
import { useCallback, useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text } from '@tarojs/components'
import type { FollowItem } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'

type TabKey = 'following' | 'followers'

const GROUPS: Array<{ label: string; types: string[] }> = [
  { label: '个人', types: ['user'] },
  { label: '企业 / 机构', types: ['org'] },
  { label: '项目', types: ['content.project'] },
  { label: '产品', types: ['content.product'] },
  { label: '活动', types: ['content.event'] },
  { label: '会议', types: ['content.meeting'] },
]

// 关注与粉丝：两个 Tab；关注列表按个人/企业/项目/产品等分类展示。
export default function Follows() {
  const [tab, setTab] = useState<TabKey>('following')
  const [items, setItems] = useState<FollowItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const load = useCallback(async (t: TabKey) => {
    setLoading(true)
    try {
      await ensureLogin()
      const res = t === 'following' ? await api.following() : await api.followers()
      setItems(res.items ?? [])
      setError(false)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load(tab)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab])

  const openTarget = (it: FollowItem) => {
    const ref = `${it.target.type}:${it.target.id}`
    const url =
      it.target.type === 'user' || it.target.type === 'org'
        ? `/pages/card/index?ref=${encodeURIComponent(ref)}`
        : `/pages/content/detail?ref=${encodeURIComponent(ref)}`
    void Taro.navigateTo({ url })
  }

  const groups = GROUPS.map((g) => ({
    ...g,
    items: items
      .filter((it) => g.types.includes(it.target.type))
      .sort((a, b) => (b.created_at || '').localeCompare(a.created_at || '')),
  })).filter((g) => g.items.length > 0)

  return (
    <View className={`page ${fontClass()}`}>
      <View className="tabs">
        <Text className={tab === 'following' ? 'tabs__item tabs__item--active' : 'tabs__item'} onClick={() => setTab('following')}>
          我的关注
        </Text>
        <Text className={tab === 'followers' ? 'tabs__item tabs__item--active' : 'tabs__item'} onClick={() => setTab('followers')}>
          我的粉丝
        </Text>
      </View>

      <StateView
        loading={loading && items.length === 0}
        error={error}
        empty={!error && items.length === 0}
        emptyText={tab === 'following' ? '还没有关注的人' : '还没有粉丝'}
        onRetry={() => void load(tab)}
      >
        {groups.map((g) => (
          <View key={g.label} className="follow-group">
            <Text className="section-title">{g.label}</Text>
            <View className="menu">
              {g.items.map((it, i) => (
                <View
                  key={`${it.follower_id}-${it.target.type}-${it.target.id}-${i}`}
                  className="menu__item"
                  onClick={() => openTarget(it)}
                >
                  <Text>{it.title || `${it.target.type}:${it.target.id}`}</Text>
                </View>
              ))}
            </View>
          </View>
        ))}
      </StateView>
    </View>
  )
}
