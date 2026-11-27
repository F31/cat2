import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text } from '@tarojs/components'
import { type CircleMount } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'

const STATUS_TEXT: Record<number, string> = { 0: '待内容方确认', 1: '已通过', 2: '已拒绝' }
const KIND_TEXT: Record<string, string> = { project: '项目', product: '产品', meeting: '会议', event: '活动' }

function kindText(kind?: string): string {
  return (kind && KIND_TEXT[kind]) || '内容'
}

function fmtTime(v?: string): string {
  if (!v) return ''
  return v.slice(0, 16).replace('T', ' ')
}

// 挂载申请：我发起的挂载 + 待我确认的挂载。
export default function MountApplications() {
  const [applied, setApplied] = useState<CircleMount[]>([])
  const [pending, setPending] = useState<CircleMount[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const load = async () => {
    setLoading(true)
    try {
      await ensureLogin()
      const [mine, incoming] = await Promise.all([api.appliedCircleMounts(), api.pendingMounts()])
      setApplied(mine.items ?? [])
      setPending(incoming.items ?? [])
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

  const decide = async (m: CircleMount, approve: boolean) => {
    try {
      await api.decideCircleMount(m.id, approve)
      Taro.showToast({ title: approve ? '已同意挂载' : '已拒绝挂载', icon: 'success' })
      void load()
    } catch {
      Taro.showToast({ title: '操作失败', icon: 'none' })
    }
  }

  const withdraw = async (m: CircleMount) => {
    const r = await Taro.showModal({
      title: '取消挂载',
      content: `确定取消「${m.circle_name || '该圈子'}」的挂载吗？`,
      confirmText: '取消挂载',
      confirmColor: '#C2410C',
    }).catch(() => null)
    if (!r?.confirm) return
    try {
      await api.withdrawCircleMount(m.id)
      setApplied((prev) => prev.filter((x) => x.id !== m.id))
      Taro.showToast({ title: '已取消挂载', icon: 'success' })
    } catch {
      Taro.showToast({ title: '取消失败，请重试', icon: 'none' })
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="detail-block">
        <Text className="detail-block__title">挂载申请：{applied.length} 条</Text>
        <Text className="form-field__label">我发起或收到的挂载申请；通过后会展示在对应圈子。</Text>
      </View>
      <StateView
        loading={loading}
        error={error}
        empty={!error && applied.length === 0 && pending.length === 0}
        emptyText="暂无挂载申请"
        onRetry={() => void load()}
      >
        {applied.length > 0 ? (
          <>
            <Text className="menu-section__title">我发起的挂载</Text>
            <View className="apply-list">
              {applied.map((m) => (
                <View key={m.id} className="apply-card">
                  <View className="apply-card__head">
                    <Text className="apply-card__kind">{kindText(m.kind)}</Text>
                    <Text
                      className={`apply-card__status apply-card__status--${
                        m.approval_status === 1 ? 'ok' : m.approval_status === 2 ? 'bad' : 'pending'
                      }`}
                    >
                      {STATUS_TEXT[m.approval_status] ?? '处理中'}
                    </Text>
                  </View>
                  <Text className="apply-card__title">{m.title || m.item_ref}</Text>
                  <View className="apply-card__meta">
                    <Text className="apply-card__meta-label">圈子</Text>
                    <Text className="apply-card__meta-value">{m.circle_name || '未命名圈子'}</Text>
                  </View>
                  <View className="apply-card__meta">
                    <Text className="apply-card__meta-label">申请时间</Text>
                    <Text className="apply-card__meta-value">{fmtTime(m.created_at) || '—'}</Text>
                  </View>
                  <View className="apply-card__foot">
                    <Text className="apply-card__hint">
                      {m.approval_status === 1 ? '已挂载到该圈子' : m.approval_status === 2 ? '内容方已拒绝' : '等待内容方处理'}
                    </Text>
                    {m.approval_status !== 2 ? (
                      <Text className="apply-card__action" onClick={() => void withdraw(m)}>
                        取消挂载
                      </Text>
                    ) : null}
                  </View>
                </View>
              ))}
            </View>
          </>
        ) : null}

        {pending.length > 0 ? (
          <>
            <Text className="menu-section__title">待我确认</Text>
            <View className="apply-list">
              {pending.map((m) => (
                <View key={m.id} className="apply-card">
                  <View className="apply-card__head">
                    <Text className="apply-card__kind">{kindText(m.kind)}</Text>
                    <Text className="apply-card__status apply-card__status--pending">待我确认</Text>
                  </View>
                  <Text className="apply-card__title">{m.title || m.item_ref}</Text>
                  <View className="apply-card__meta">
                    <Text className="apply-card__meta-label">圈子</Text>
                    <Text className="apply-card__meta-value">{m.circle_name || '未命名圈子'}</Text>
                  </View>
                  <View className="apply-card__meta">
                    <Text className="apply-card__meta-label">申请时间</Text>
                    <Text className="apply-card__meta-value">{fmtTime(m.created_at) || '—'}</Text>
                  </View>
                  <View className="apply-card__foot apply-card__foot--actions">
                    <Text className="apply-card__reject" onClick={() => void decide(m, false)}>
                      拒绝
                    </Text>
                    <Text className="apply-card__approve" onClick={() => void decide(m, true)}>
                      同意挂载
                    </Text>
                  </View>
                </View>
              ))}
            </View>
          </>
        ) : null}
      </StateView>
    </View>
  )
}
