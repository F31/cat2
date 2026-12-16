import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro, { useDidShow, usePullDownRefresh, useReachBottom, useShareAppMessage } from '@tarojs/taro'
import { View, Text } from '@tarojs/components'
import type { HomeFeedData } from '@catcube/api-client'
import { api } from '../../services/request'
import { requirePublishReady } from '../../services/onboardGate'
import { openCardEditor } from '../../services/cardEntry'
import ContentCard from '../../components/ContentCard'
import ProfilePromptBar from '../../components/ProfilePromptBar'
import StateView from '../../components/StateView'
import NavBar from '../../components/NavBar'
import { getToken } from '../../utils/token'

const PAGE = 20

function dedupeCards<T extends { ref: string }>(list: T[], seen: Set<string>): T[] {
  const out: T[] = []
  for (const item of list) {
    if (seen.has(item.ref)) continue
    seen.add(item.ref)
    out.push(item)
  }
  return out
}

// 广场 Tab：为你推荐 + 最新发布；无类型 Tab。
export default function Square() {
  const [data, setData] = useState<HomeFeedData | null>(null)
  const [offset, setOffset] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [errorText, setErrorText] = useState('')
  const [hasMore, setHasMore] = useState(true)
  const [headerTop, setHeaderTop] = useState(64)

  useEffect(() => {
    try {
      const info = Taro.getSystemInfoSync()
      const status = info.statusBarHeight ?? 20
      let nav = 44
      const rect = Taro.getMenuButtonBoundingClientRect?.()
      if (rect && rect.height > 0) nav = rect.height + Math.max(0, rect.top - status) * 2
      setHeaderTop(status + nav)
    } catch {
      /* 兜底 */
    }
  }, [])

  const load = async (nextOffset: number, append: boolean) => {
    setLoading(true)
    try {
      const res = await api.getHomeFeed(nextOffset, PAGE)
      setData((prev) => {
        if (!append || !prev) return res
        const seen = new Set<string>()
        const latest = dedupeCards([...prev.latest, ...(res.latest ?? [])], seen)
        return { ...prev, latest, next_offset: res.next_offset }
      })
      setHasMore((res.latest ?? []).length >= PAGE)
      setOffset(res.next_offset)
      setError(false)
    } catch (e) {
      if (!append) setError(true)
      const msg = e instanceof Error ? e.message : String(e)
      setErrorText(msg)
      Taro.showToast({ title: '加载失败，请重试', icon: 'none' })
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load(0, false)
  })

  useReachBottom(() => {
    if (hasMore && !loading) void load(offset, true)
  })

  usePullDownRefresh(async () => {
    await load(0, false)
    Taro.stopPullDownRefresh()
  })

  useShareAppMessage(() => ({
    title: '猫平方 · 找对人，办成事',
    path: '/pages/discover/index',
  }))

  const openCard = (card: HomeFeedData['latest'][number]) => {
    void api.trackMatchClick(card.ref).catch(() => undefined)
    const url =
      card.type === 'user' || card.type === 'org'
        ? `/pages/card/index?ref=${encodeURIComponent(card.ref)}`
        : `/pages/content/detail?ref=${encodeURIComponent(card.ref)}`
    Taro.navigateTo({ url })
  }

  const recSeen = new Set<string>()
  const recommended = dedupeCards(data?.recommended ?? [], recSeen)
  const latest = dedupeCards(data?.latest ?? [], recSeen)

  return (
    <>
      <NavBar
        title="MAO²"
        background="#F6C7C3"
      />
      <View className="square-top" style={{ top: `${headerTop}px` }}>
        <View className="square-top__row">
          <View className="square-search" onClick={() => Taro.navigateTo({ url: '/pages/search/index' })}>
            <View className="square-search__icon" />
            <Text className="square-search__text">搜索</Text>
          </View>
          <View
            className="square-publish"
            onClick={() => {
              if (!getToken()) {
                void Taro.navigateTo({ url: '/pages/auth/enter' })
                return
              }
              void (async () => {
                if (!(await requirePublishReady())) return
                void Taro.navigateTo({ url: '/pages/content/publish' })
              })()
            }}
          >
            <Text>发布</Text>
          </View>
        </View>
      </View>
      <View className={`page square-page ${fontClass()}`}>
      {getToken() && data ? (
        <ProfilePromptBar
          completion={data.profile_progress}
          onTap={() => void openCardEditor('edit')}
        />
      ) : null}

      <StateView
        loading={loading && !data}
        error={error}
        errorText={errorText ? `加载失败：${errorText}` : '加载失败，点击重试'}
        empty={!error && !loading && recommended.length === 0 && latest.length === 0}
        emptyText={getToken() ? '暂无公开内容' : '暂无公开内容，登录后可获得匹配推荐'}
        onRetry={() => void load(0, false)}
      >
        {recommended.length > 0 ? (
          <>
            <View className="section-title">为你推荐</View>
            <View className="card-list">
              {recommended.map((c) => (
                <ContentCard key={`rec-${c.ref}`} card={c} showScore={Boolean(getToken())} onClick={openCard} />
              ))}
            </View>
          </>
        ) : null}

        <View className="section-title">最新发布</View>
        <View className="card-list">
          {latest.map((c) => (
            <ContentCard key={`latest-${c.ref}`} card={c} onClick={openCard} />
          ))}
        </View>
      </StateView>

      {hasMore ? (
        <Text className="feed-loading">{loading ? '加载中…' : '上滑加载更多'}</Text>
      ) : latest.length > 0 ? (
        <Text className="feed-loading">没有更多了</Text>
      ) : null}
      </View>
    </>
  )
}
