import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text } from '@tarojs/components'
import { type SignupItem } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'

const KIND_LABEL: Record<string, string> = { event: '活动', meeting: '会议' }

// 我的活动：当前用户已报名的活动/会议，点开进入内容详情。
export default function MyActivities() {
  const [items, setItems] = useState<SignupItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const load = async () => {
    setLoading(true)
    try {
      await ensureLogin()
      const res = await api.mySignups()
      setItems(res.items ?? [])
      setError(false)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load()
  })

  const open = (item: SignupItem) => {
    Taro.navigateTo({ url: `/pages/content/detail?ref=${encodeURIComponent(`content.${item.item.kind}:${item.item.id}`)}` })
  }

  return (
    <View className={`page ${fontClass()}`}>
      <StateView
        loading={loading}
        error={error}
        empty={!error && items.length === 0}
        emptyText="还没有报名活动或会议"
        onRetry={() => void load()}
      >
        <View className="activity-list">
          {items.map((it) => (
            <View key={`${it.item.kind}:${it.item.id}`} className="activity-card" onClick={() => open(it)}>
              <View className="activity-card__head">
                <Text className="activity-card__kind">{KIND_LABEL[it.item.kind] ?? '内容'}</Text>
                <Text className="activity-card__signed">已报名</Text>
              </View>
              <Text className="activity-card__title">{it.item.title}</Text>
              <View className="activity-card__meta-row">
                <Text className="activity-card__meta-label">时间</Text>
                <Text className="activity-card__meta-value">
                  {fmtRange(it.item.fields?.start_at, it.item.fields?.end_at)}
                </Text>
              </View>
              {it.item.fields?.location ? (
                <View className="activity-card__meta-row">
                  <Text className="activity-card__meta-label">地点</Text>
                  <Text className="activity-card__meta-value">{String(it.item.fields.location)}</Text>
                </View>
              ) : null}
              <View className="activity-card__meta-row">
                <Text className="activity-card__meta-label">报名</Text>
                <Text className="activity-card__meta-value">{fmtTime(it.signed_up_at)}</Text>
              </View>
              <View className="activity-card__foot">
                <Text className="activity-card__more">查看详情</Text>
                <Text className="activity-card__arrow">›</Text>
              </View>
            </View>
          ))}
        </View>
      </StateView>
    </View>
  )
}

function fmtRange(start: unknown, end: unknown): string {
  const a = fmtTime(start)
  const b = fmtTime(end)
  if (a && b) return `${a} 至 ${b}`
  return a || b || '时间待定'
}

function fmtTime(v: unknown): string {
  if (typeof v !== 'string' || !v) return ''
  return v.slice(0, 16).replace('T', ' ')
}
