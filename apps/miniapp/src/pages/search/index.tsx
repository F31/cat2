import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text, Input, Button } from '@tarojs/components'
import type { DiscoveryCard } from '@catcube/api-client'
import { api } from '../../services/request'
import { parseSearch, isAiUnavailable, AI_SEARCH } from '../../services/ai'
import AiEntry from '../../ai-entry'
import ContentCard from '../../components/ContentCard'
import StateView from '../../components/StateView'
import TagPicker from '../../components/TagPicker'

const TABS: { label: string; value: string }[] = [
  { label: '全部', value: '' },
  { label: '人', value: 'user' },
  { label: '企业', value: 'org' },
  { label: '项目', value: 'content.project' },
  { label: '产品', value: 'content.product' },
  { label: '会议', value: 'content.meeting' },
  { label: '活动', value: 'content.event' },
]

// 搜索页：关键词与标签独立可用；空态「没有找到相关内容」，错误可重试。
export default function Search() {
  const [q, setQ] = useState('')
  const [type, setType] = useState('')
  const [items, setItems] = useState<DiscoveryCard[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(false)
  const [nextCursor, setNextCursor] = useState('')
  const [history, setHistory] = useState<string[]>([])
  const [region, setRegion] = useState('')
  const [industry, setIndustry] = useState<string[]>([])

  const HISTORY_KEY = 'catcube.search.history'
  useEffect(() => {
    try {
      const raw = Taro.getStorageSync(HISTORY_KEY)
      if (Array.isArray(raw)) setHistory(raw.filter((x): x is string => typeof x === 'string').slice(0, 10))
    } catch {
      /* 历史读取失败不影响搜索 */
    }
  }, [])

  const remember = (term: string) => {
    const v = term.trim()
    if (!v) return
    setHistory((prev) => {
      const next = [v, ...prev.filter((x) => x !== v)].slice(0, 10)
      try {
        Taro.setStorageSync(HISTORY_KEY, next)
      } catch {
        /* 存储失败不阻断搜索 */
      }
      return next
    })
  }

  const clearHistory = () => {
    setHistory([])
    try {
      Taro.removeStorageSync(HISTORY_KEY)
    } catch {
      /* 忽略 */
    }
  }

  // AI 智能搜索：自然语言 → 结构化条件；失败（030001）回退关键词搜索并提示
  const runAI = async () => {
    if (!q.trim()) {
      Taro.showToast({ title: '请先描述你要找什么', icon: 'none' })
      return
    }
    setLoading(true)
    try {
      const parsed = await parseSearch(q)
      const nextType = parsed.type ?? ''
      setType(nextType)
      if (parsed.keyword) setQ(parsed.keyword)
      const res = await api.search({
        q: parsed.keyword || q,
        type: nextType || undefined,
        region: parsed.region || region || undefined,
        industry: parsed.industry ?? (industry.length ? industry : undefined),
        need: parsed.need,
        offer: parsed.offer,
        limit: 20,
      })
      setItems(res.items ?? [])
      setNextCursor(res.next_cursor ?? '')
      setError(false)
      remember(parsed.keyword || q)
    } catch (e) {
      if (isAiUnavailable(e)) {
        Taro.showToast({ title: 'AI 暂不可用，已按关键词搜索', icon: 'none' })
        await run(type)
      } else {
        setError(true)
        Taro.showToast({ title: '搜索失败', icon: 'none' })
      }
    } finally {
      setLoading(false)
    }
  }

  const run = async (nextType = type, keyword = q, nextRegion = region, nextIndustry = industry) => {
    setLoading(true)
    try {
      const res = await api.search({
        q: keyword,
        type: nextType || undefined,
        region: nextRegion || undefined,
        industry: nextIndustry.length ? nextIndustry : undefined,
        limit: 20,
      })
      setItems(res.items ?? [])
      setNextCursor(res.next_cursor ?? '')
      setError(false)
      remember(keyword)
    } catch {
      setError(true)
      Taro.showToast({ title: '搜索失败', icon: 'none' })
    } finally {
      setLoading(false)
    }
  }

  const loadMore = async () => {
    if (!nextCursor || loading) return
    setLoading(true)
    try {
      const res = await api.search({
        q,
        type: type || undefined,
        region: region || undefined,
        industry: industry.length ? industry : undefined,
        limit: 20,
        cursor: nextCursor,
      })
      setItems((prev) => [...(prev ?? []), ...(res.items ?? [])])
      setNextCursor(res.next_cursor ?? '')
    } catch {
      Taro.showToast({ title: '加载更多失败', icon: 'none' })
    } finally {
      setLoading(false)
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="search-row">
        <Input
          className="search-row__input"
          value={q}
          placeholder="输入标题或正文关键词"
          confirmType="search"
          onInput={(e) => setQ(e.detail.value)}
          onConfirm={() => void run()}
        />
        <Button className="search-row__btn" size="mini" onClick={() => void run()}>
          搜索
        </Button>
      </View>
      <AiEntry
        flag={AI_SEARCH}
        hint="用一句话描述，例如「上海找钣金供应商」"
        buttonLabel="AI 智能搜索"
        validate={() => (q.trim() ? null : '请先描述你要找什么')}
        run={() => runAI()}
      />

      <View className="search-filters">
        <View className="search-filters__head">
          <Text className="search-filters__title">筛选</Text>
          {region || industry.length ? (
            <Text
              className="search-filters__clear"
              onClick={() => {
                setRegion('')
                setIndustry([])
                void run(type, q, '', [])
              }}
            >
              清除筛选
            </Text>
          ) : null}
        </View>
        <TagPicker
          label="区域"
          dimension="region"
          multiple={false}
          value={region ? [region] : []}
          onChange={(v) => {
            const next = v[0] ?? ''
            setRegion(next)
            void run(type, q, next, industry)
          }}
        />
        <TagPicker
          label="行业（可多选）"
          dimension="industry"
          value={industry}
          onChange={(v) => {
            setIndustry(v)
            void run(type, q, region, v)
          }}
        />
      </View>

      {items === null ? (
        <View className="search-history">
          <View className="search-history__head">
            <Text className="search-history__title">历史搜索</Text>
            {history.length > 0 ? (
              <Text className="search-history__clear" onClick={clearHistory}>
                清空
              </Text>
            ) : null}
          </View>
          {history.length > 0 ? (
            <View className="search-history__chips">
              {history.map((term) => (
                <Text
                  key={term}
                  className="search-history__chip"
                  onClick={() => {
                    setQ(term)
                    void run(type, term)
                  }}
                >
                  {term}
                </Text>
              ))}
            </View>
          ) : (
            <Text className="search-history__empty">暂无历史搜索，试试搜项目、产品或企业</Text>
          )}
        </View>
      ) : null}

      <View className="tabs">
        {TABS.map((t) => (
          <Text
            key={t.value || 'all'}
            className={t.value === type ? 'tabs__item tabs__item--active' : 'tabs__item'}
            onClick={() => {
              setType(t.value)
              void run(t.value)
            }}
          >
            {t.label}
          </Text>
        ))}
      </View>

      <StateView
        loading={loading && items === null}
        error={error && items === null}
        empty={items !== null && items.length === 0}
        emptyText="没有找到相关内容"
        onRetry={() => void run()}
      >
        <View className="card-list">
          {(items ?? []).map((c) => (
            <ContentCard
              key={c.ref}
              card={c}
              onClick={(card) => {
                void api.trackMatchClick(card.ref).catch(() => undefined)
                const url =
                  card.type === 'user' || card.type === 'org'
                    ? `/pages/card/index?ref=${encodeURIComponent(card.ref)}`
                    : `/pages/content/detail?ref=${encodeURIComponent(card.ref)}`
                Taro.navigateTo({ url })
              }}
            />
          ))}
        </View>
        {nextCursor ? (
          <Button className="btn-secondary" size="mini" loading={loading} onClick={() => void loadMore()}>
            加载更多
          </Button>
        ) : null}
      </StateView>
      <View style={{ height: loading ? '0' : '0' }} />
    </View>
  )
}
