import { useCallback, useEffect, useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button, Input } from '@tarojs/components'
import type { Circle, CircleDiscoverItem, HomeFeedData } from '@catcube/api-client'
import { api } from '../services/request'
import { ensureLogin } from '../services/auth'
import { getToken } from '../utils/token'
import StateView from './StateView'
import ContentCard from './ContentCard'

type Filter = 'all' | 'person' | 'circle' | 'event'
type MineTab = 'joined' | 'created'

const FILTERS: Array<{ key: Filter; label: string }> = [
  { key: 'all', label: '推荐' },
  { key: 'person', label: '推人' },
  { key: 'circle', label: '推圈' },
  { key: 'event', label: '推活动会议' },
]

const STATUS_LABEL: Record<number, string> = { 0: '进行中', 1: '已结束', 2: '已解散', 3: '已封禁', 4: '已归档' }

export default function CircleChannel({ refreshKey = 0 }: { refreshKey?: number }) {
  const [view, setView] = useState<'square' | 'mine'>('square')
  const [filter, setFilter] = useState<Filter>('all')
  const [mineTab, setMineTab] = useState<MineTab>('joined')
  const [home, setHome] = useState<HomeFeedData | null>(null)
  const [discover, setDiscover] = useState<CircleDiscoverItem[]>([])
  const [circles, setCircles] = useState<Circle[]>([])
  const [code, setCode] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [discoverErr, setDiscoverErr] = useState(false)
  const [mineErr, setMineErr] = useState(false)
  // 圈子搜索：按名称/简介检索（后端 discover 支持 q）
  const [keyword, setKeyword] = useState('')
  const [, setAuthTick] = useState(0)

  const loadMine = useCallback(async () => {
    const res = await api.listCircles()
    setCircles(res.items ?? [])
  }, [])

  const loadDiscover = useCallback(async () => {
    const res = await api.discoverCircles({ q: keyword.trim() || undefined, limit: 50 })
    setDiscover(res.items ?? [])
  }, [keyword])

  useEffect(() => {
    if (!getToken() || view !== 'square') return
    const t = setTimeout(() => {
      void loadDiscover().catch(() => setDiscoverErr(true))
    }, 300)
    return () => clearTimeout(t)
  }, [keyword, view, loadDiscover])

  const load = useCallback(async () => {
    if (!getToken()) {
      setCircles([])
      setDiscover([])
      setLoading(false)
      return
    }
    setLoading(true)
    setError(false)
    setDiscoverErr(false)
    setMineErr(false)
    await ensureLogin().catch(() => undefined)
    const settle = async (fn: () => Promise<void>) => {
      try {
        await fn()
        return true
      } catch {
        return false
      }
    }
    const [dOk, mOk] = await Promise.all([settle(loadDiscover), settle(loadMine)])
    setDiscoverErr(!dOk)
    setMineErr(!mOk)
    setError(!dOk && !mOk)
    setLoading(false)
  }, [loadDiscover, loadMine])

  // 每次回到圈子 Tab 都重新拉取，确保新建/解散/退出后的状态立即刷新。
  useDidShow(() => {
    setAuthTick((v) => v + 1)
    void load()
  })

  useEffect(() => {
    if (refreshKey > 0) void load()
  }, [load, refreshKey])

  useEffect(() => {
    if (home) return
    void api
      .getHomeFeed(0, 30)
      .then(setHome)
      .catch(() => undefined)
  }, [home])

  const join = async () => {
    if (!code.trim()) return
    try {
      await ensureLogin()
      const c = await api.joinCircle(code.trim())
      setCode('')
      Taro.navigateTo({ url: `/pages/circle/detail?id=${c.id}` })
    } catch (e) {
      const msg = e instanceof Error ? e.message.replace(/^circle:\s*/i, '') : ''
      Taro.showToast({ title: msg || '邀请码无效或已失效', icon: 'none' })
    }
  }

  const allCards = [...(home?.recommended ?? []), ...(home?.latest ?? [])]
  const seen = new Set<string>()
  const uniqueCards = allCards.filter((c) => {
    if (seen.has(c.ref)) return false
    seen.add(c.ref)
    return true
  })
  const people = uniqueCards.filter((c) => c.type === 'user' || c.type === 'org')
  const events = uniqueCards.filter((c) => c.type === 'content.event' || c.type === 'content.meeting')

  const openCard = (card: (typeof uniqueCards)[number]) => {
    const url =
      card.type === 'user' || card.type === 'org'
        ? `/pages/card/index?ref=${encodeURIComponent(card.ref)}`
        : `/pages/content/detail?ref=${encodeURIComponent(card.ref)}`
    Taro.navigateTo({ url })
  }

  const created = circles.filter((c) => c.my_role === 1)
  const joined = circles.filter((c) => c.my_role !== 1)

  const circleCard = (c: Circle | CircleDiscoverItem) => (
    <View key={c.id} className="circle-card" onClick={() => Taro.navigateTo({ url: `/pages/circle/detail?id=${c.id}` })}>
      <View className="circle-card__head">
        <View className="circle-card__icon">
          <Text className="circle-card__icon-text">圈</Text>
        </View>
        <View className="circle-card__title-wrap">
          <Text className="circle-card__title">{c.name}</Text>
          <Text className="circle-card__meta">
            {c.member_count} 成员 · {c.type === 1 ? '小猫圈' : '大猫圈'}
            {'owner_name' in c && c.owner_name ? ` · 圈主 ${c.owner_name}` : ''}
          </Text>
        </View>
        <Text className={`circle-card__status circle-card__status--${c.apply_status === 1 ? 'pending' : c.status === 0 ? 'active' : 'closed'}`}>
          {c.apply_status === 1 ? '待审核' : (STATUS_LABEL[c.status] ?? '查看')}
        </Text>
      </View>
      <Text className="circle-card__intro">{c.intro || '暂无简介'}</Text>
    </View>
  )

  const section = (title: string, list: Circle[]) =>
    list.length > 0 ? (
      <View className="circle-section">
        <Text className="circle-section__title">{title}</Text>
        {list.map(circleCard)}
      </View>
    ) : null

  const renderSquare = () => {
    if (filter === 'circle') {
      return (
        <StateView
          loading={loading}
          error={discoverErr}
          empty={discover.length === 0}
          emptyText="还没有可发现的圈子"
          onRetry={() => void load()}
        >
          <View className="circle-list">{discover.map(circleCard)}</View>
        </StateView>
      )
    }
    if (filter === 'person') {
      return (
        <StateView loading={!home} empty={people.length === 0} emptyText="暂无可推荐的人或企业">
          <View className="card-list">{people.map((c) => <ContentCard key={c.ref} card={c} onClick={openCard} />)}</View>
        </StateView>
      )
    }
    if (filter === 'event') {
      return (
        <StateView loading={!home} empty={events.length === 0} emptyText="暂无可推荐的活动或会议">
          <View className="card-list">{events.map((c) => <ContentCard key={c.ref} card={c} onClick={openCard} />)}</View>
        </StateView>
      )
    }
    return (
      <View>
        <View className="circle-section__title">推荐圈子</View>
        <View className="circle-list">{discover.slice(0, 4).map(circleCard)}</View>
        <View className="circle-section__title">推荐人脉</View>
        <View className="card-list">{people.slice(0, 3).map((c) => <ContentCard key={c.ref} card={c} onClick={openCard} />)}</View>
        <View className="circle-section__title">活动与会议</View>
        <View className="card-list">{events.slice(0, 3).map((c) => <ContentCard key={c.ref} card={c} onClick={openCard} />)}</View>
      </View>
    )
  }

  const renderMine = () => {
    const list = mineTab === 'created' ? created : joined
    const doing = list.filter((c) => c.status === 0)
    const closed = list.filter((c) => c.status !== 0)
    return (
      <View>
        <View className="circle-mine-head">
          <Text className="circle-mine-title">我的圈子</Text>
          <Text className="circle-mine-back" onClick={() => setView('square')}>返回圈子 ›</Text>
        </View>
        <View className="circle-seg circle-seg--mine">
          <Text className={mineTab === 'joined' ? 'circle-seg__item circle-seg__item--active' : 'circle-seg__item'} onClick={() => setMineTab('joined')}>
            我加入
          </Text>
          <Text className={mineTab === 'created' ? 'circle-seg__item circle-seg__item--active' : 'circle-seg__item'} onClick={() => setMineTab('created')}>
            我创建
          </Text>
        </View>
        <StateView
          loading={loading}
          error={mineErr}
          empty={circles.length === 0}
          emptyText="还没有圈子，去广场逛逛或创建一个"
          onRetry={() => void load()}
        >
          {section('进行中', doing)}
          {section('已结束', closed)}
          {circles.length > 0 && doing.length === 0 && closed.length === 0 ? (
            <Text className="circle-empty-text">该分类暂无圈子</Text>
          ) : null}
        </StateView>
        <Button className="btn-secondary circle-create-btn" onClick={() => Taro.navigateTo({ url: '/pages/circle/create' })}>
          ＋ 创建新圈子
        </Button>
        <View className="circle-invite">
          <Text className="circle-invite__label">通过邀请码加入</Text>
          <View className="circle-invite__row">
            <Input className="circle-invite__input" value={code} placeholder="输入邀请码" onInput={(e) => setCode(e.detail.value)} />
            <Button className="btn-primary circle-invite__btn" size="mini" onClick={() => void join()}>加入</Button>
          </View>
        </View>
      </View>
    )
  }

  if (!getToken()) {
    return (
      <View className="page">
        <View className="circle-guest">
          <Text className="circle-guest__title">登录后查看圈子</Text>
          <Text className="circle-guest__desc">圈子包含成员、动态、需求与圈内发布，仅登录用户可浏览。</Text>
          <Button className="btn-primary" onClick={() => Taro.navigateTo({ url: '/pages/auth/enter' })}>
            去登录
          </Button>
        </View>
      </View>
    )
  }

  return (
    <View className="circle-channel">
      {view === 'square' ? (
        <>
          {/* 圈子搜索：按名称/简介检索 */}
          <View className="circle-search">
            <Input
              className="circle-search__input"
              value={keyword}
              placeholder="搜索圈子名称 / 简介"
              confirmType="search"
              onInput={(e) => setKeyword(e.detail.value)}
              onConfirm={() => void loadDiscover()}
            />
            {keyword ? (
              <Text
                className="circle-search__clear"
                onClick={() => {
                  setKeyword('')
                }}
              >
                清空
              </Text>
            ) : null}
          </View>
          <View className="circle-seg">
            {FILTERS.map((f) => (
              <Text
                key={f.key}
                className={filter === f.key ? 'circle-seg__item circle-seg__item--active' : 'circle-seg__item'}
                onClick={() => setFilter(f.key)}
              >
                {f.label}
              </Text>
            ))}
          </View>
          <View className="circle-my-entry" onClick={() => setView('mine')}>
            <View className="circle-my-entry__icon"><Text>圈</Text></View>
            <View className="circle-my-entry__body">
              <Text className="circle-my-entry__title">我的圈子</Text>
              <Text className="circle-my-entry__sub">查看我加入 / 创建的圈子</Text>
            </View>
            <Text className="circle-my-entry__arrow">›</Text>
          </View>
          <View className="circle-body">
            {error ? <StateView loading={false} error onRetry={() => void load()} /> : renderSquare()}
          </View>
        </>
      ) : (
        <View className="circle-body">{renderMine()}</View>
      )}
    </View>
  )
}
