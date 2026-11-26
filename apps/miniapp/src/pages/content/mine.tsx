import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'

interface MineItem {
  id: string
  kind: string
  title: string
  status: number
}

const STATUS_LABEL: Record<number, string> = { 0: '审核中', 1: '展示中', 2: '已下架' }

// 我的发布：按类型筛选，点进入详情，右上发布入口。
export default function MyContents() {
  const [kind, setKind] = useState('')
  const [items, setItems] = useState<MineItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const load = async (k: string) => {
    setLoading(true)
    try {
      await ensureLogin()
      const res = await api.myContents(k || undefined)
      setItems(((res.items ?? []) as unknown as MineItem[]).filter((it) => it.status !== 2))
      setError(false)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load(kind)
  })

  const kinds = [
    { key: '', label: '全部' },
    { key: 'project', label: '项目' },
    { key: 'product', label: '产品' },
    { key: 'meeting', label: '会议' },
    { key: 'event', label: '活动' },
  ]
  const kindLabel = (k: string) => kinds.find((x) => x.key === k)?.label ?? '内容'

  const remove = async (it: MineItem) => {
    const r = await Taro.showModal({
      title: '确认删除？',
      content: '删除后内容将下架并不可恢复，确定删除吗？',
      confirmText: '删除',
      confirmColor: '#e54d42',
    })
    if (!r.confirm) return
    try {
      await api.closeContent(it.id)
      setItems((prev) => prev.filter((x) => x.id !== it.id))
      Taro.showToast({ title: '已删除', icon: 'success' })
    } catch (e) {
      Taro.showToast({ title: e instanceof Error ? e.message : '删除失败', icon: 'none' })
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="tabs">
        {kinds.map((k) => (
          <Text
            key={k.key || 'all'}
            className={k.key === kind ? 'tabs__item tabs__item--active' : 'tabs__item'}
            onClick={() => {
              setKind(k.key)
              void load(k.key)
            }}
          >
            {k.label}
          </Text>
        ))}
      </View>

      <StateView
        loading={loading && items.length === 0}
        error={error}
        empty={!error && items.length === 0}
        emptyText="还没有发布内容"
        onRetry={() => void load(kind)}
      >
        <View className="menu menu--cards">
          {items.map((it) => (
            <View
              key={it.id}
              className="menu__item menu__item--card"
              onClick={() =>
                Taro.navigateTo({ url: `/pages/content/detail?ref=${encodeURIComponent(`content.${it.kind}:${it.id}`)}` })
              }
            >
              <View className="mine-card__head">
                <Text className="content-card__type">{kindLabel(it.kind)}</Text>
                <Text className="mine-card__status">{STATUS_LABEL[it.status] ?? it.status}</Text>
              </View>
              <Text className="mine-card__title">{it.title}</Text>
              <Text className="mine-card__hint">
                {it.status === 0 ? '审核中，修改后需重新审核' : '展示中，修改后需重新审核'}
              </Text>
              <View className="mine-card__actions">
                <Button
                  size="mini"
                  className="btn-secondary mine-card__btn"
                  onClick={(e) => {
                    e.stopPropagation()
                    Taro.navigateTo({ url: `/pages/content/publish?id=${it.id}` })
                  }}
                >
                  修改
                </Button>
                <Button
                  size="mini"
                  className="btn-danger mine-card__btn"
                  onClick={(e) => {
                    e.stopPropagation()
                    void remove(it)
                  }}
                >
                  删除
                </Button>
              </View>
            </View>
          ))}
        </View>
      </StateView>

      <Button className="btn-primary" onClick={() => Taro.navigateTo({ url: `/pages/content/publish${kind ? `?kind=${kind}` : ''}` })}>
        发布新内容
      </Button>
    </View>
  )
}
