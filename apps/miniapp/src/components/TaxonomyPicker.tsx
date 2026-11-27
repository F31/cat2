import { useEffect, useRef, useState } from 'react'
import { View, Text, Input, ScrollView } from '@tarojs/components'
import Taro from '@tarojs/taro'
import type { DictItem } from '@catcube/api-client'
import { api } from '../services/request'

export interface TaxonomyPickerProps {
  label: string
  dimension: string
  value: string[]
  multiple?: boolean
  max?: number
  parentCode?: string
  searchable?: boolean
  required?: boolean
  onChange: (codes: string[]) => void
}

interface RecentItem {
  code: string
  name: string
  count: number
  last: number
}

const recentKey = (dimension: string) => `catcube.taxonomy.${dimension}`

// 区域选择统一提供“全国”首选项；即使字典种子尚未导入也可见。
const NATIONAL: DictItem = { code: '0', name: '全国', sort: -1, has_children: false }

function withNational(dimension: string, items: DictItem[]): DictItem[] {
  if (dimension !== 'region' || items.some((x) => x.code === NATIONAL.code)) return items
  return [NATIONAL, ...items]
}

function loadRecent(dimension: string): RecentItem[] {
  try {
    const raw = Taro.getStorageSync(recentKey(dimension)) as RecentItem[] | ''
    return Array.isArray(raw) ? raw : []
  } catch {
    return []
  }
}

function topRecent(list: RecentItem[], n = 3): RecentItem[] {
  return [...list].sort((a, b) => b.count - a.count || b.last - a.last).slice(0, n)
}

// 分级字典选择器：根节点 → 逐级下钻 + 关键词搜索 + 最近使用 Top3。
// 兼容 industry/region/cooperation_demand/cooperation_supply/field/subject_type。
export default function TaxonomyPicker({
  label,
  dimension,
  value,
  multiple = true,
  max,
  parentCode,
  searchable = false,
  required = false,
  onChange,
}: TaxonomyPickerProps) {
  const [open, setOpen] = useState(false)
  const [roots, setRoots] = useState<DictItem[]>([])
  const [stack, setStack] = useState<DictItem[]>([])
  const [children, setChildren] = useState<DictItem[]>([])
  const [loading, setLoading] = useState(false)
  const [draft, setDraft] = useState<string[]>(value)
  const [keyword, setKeyword] = useState('')
  const [searchItems, setSearchItems] = useState<DictItem[] | null>(null)
  const [recent, setRecent] = useState<RecentItem[]>(() => loadRecent(dimension))
  const [serverRecent, setServerRecent] = useState<DictItem[] | null>(null)
  const [labelRev, setLabelRev] = useState(0)
  const labels = useRef<Record<string, string>>({})

  const remember = (items: DictItem[]) => {
    for (const it of items) labels.current[it.code] = it.name
  }

  // 根节点常驻加载：即使未打开弹层，也能显示已选名称
  useEffect(() => {
    let alive = true
    void (async () => {
      try {
        const res = await api.listDict(dimension, parentCode)
        if (!alive) return
        const items = withNational(dimension, res.items ?? [])
        setRoots(items)
        remember(items)
      } catch {
        if (alive) setRoots([])
      }
    })()
    return () => {
      alive = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dimension, parentCode])

  // 已选编码回查名称：编辑已有数据时，选中的是深层节点（区县/末级行业），
  // 根节点列表里没有，需要按编码逐个精确查询；value 变化（含异步回填）时重新解析。
  const valueKey = value.join(',')
  useEffect(() => {
    const codes = valueKey.split(',').filter(Boolean)
    const missing = codes.filter((c) => !labels.current[c]).slice(0, 10)
    if (missing.length === 0) return
    let alive = true
    void Promise.all(
      missing.map(async (code) => {
        try {
          const res = await api.listDict(dimension, undefined, code)
          const hit = (res.items ?? []).find((x) => x.code === code)
          if (hit) labels.current[code] = hit.name
        } catch {
          /* 忽略：名称缺失时回退显示编码 */
        }
      }),
    ).then(() => {
      if (alive) setLabelRev((v) => v + 1)
    })
    return () => {
      alive = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [valueKey, dimension])

  // 最近使用（跨设备）：登录态从服务端取 Top3；未登录回退本地缓存
  useEffect(() => {
    let alive = true
    void (async () => {
      try {
        const res = await api.recentDict(dimension)
        if (alive) setServerRecent(res.items ?? [])
      } catch {
        if (alive) setServerRecent(null)
      }
    })()
    return () => {
      alive = false
    }
  }, [dimension])

  // 搜索（防抖 300ms）
  useEffect(() => {
    if (!open || keyword.trim() === '') {
      setSearchItems(null)
      return
    }
    const kw = keyword.trim()
    const timer = setTimeout(() => {
      void (async () => {
        setLoading(true)
        try {
          const res = await api.listDict(dimension, undefined, kw)
          setSearchItems(res.items ?? [])
        } catch {
          setSearchItems([])
        } finally {
          setLoading(false)
        }
      })()
    }, 300)
    return () => clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [keyword, dimension, open])

  const current: DictItem[] = keyword.trim() ? searchItems ?? [] : stack.length ? children : roots

  const openSheet = () => {
    setDraft(value)
    setStack([])
    setChildren([])
    setKeyword('')
    setOpen(true)
  }

  const drill = async (item: DictItem) => {
    const base = keyword.trim() ? [] : stack
    setStack([...base, item])
    setKeyword('')
    setLoading(true)
    try {
      const res = await api.listDict(dimension, item.code)
      const items = res.items ?? []
      setChildren(items)
      remember(items)
    } catch {
      setChildren([])
    } finally {
      setLoading(false)
    }
  }

  const back = (idx: number) => {
    // idx=-1 回到根
    if (idx < 0) {
      setStack([])
      setChildren([])
      return
    }
    const next = stack.slice(0, idx + 1)
    setStack(next)
    const parent = next[next.length - 1]
    if (!parent) return
    void (async () => {
      setLoading(true)
      try {
        const res = await api.listDict(dimension, parent.code)
        setChildren(res.items ?? [])
      } finally {
        setLoading(false)
      }
    })()
  }

  const recordUse = (items: DictItem[]) => {
    if (!items.length) return
    const list = loadRecent(dimension)
    const map = new Map(list.map((x) => [x.code, x]))
    const now = Date.now()
    for (const it of items) {
      const old = map.get(it.code)
      map.set(it.code, { code: it.code, name: it.name, count: (old?.count ?? 0) + 1, last: now })
    }
    const next = [...map.values()]
      .sort((a, b) => b.count - a.count || b.last - a.last)
      .slice(0, 20)
    try {
      Taro.setStorageSync(recentKey(dimension), next)
    } catch {
      /* 忽略存储失败 */
    }
    setRecent(next)
  }

  const commit = (codes: string[]) => {
    const items = codes
      .map((c) => current.find((x) => x.code === c) ?? roots.find((x) => x.code === c))
      .filter((x): x is DictItem => Boolean(x))
    recordUse(items)
    onChange(codes)
    // 跨设备最近使用：登录态写服务端；失败不影响主流程（本地已记录）
    void api
      .touchDictRecent(dimension, codes)
      .then((r) => setServerRecent(r.items ?? []))
      .catch(() => undefined)
    setOpen(false)
    setKeyword('')
    setStack([])
  }

  const pick = (item: DictItem) => {
    remember([item])
    // 大类也可直接选：需要更细分类时点右侧「下级 ›」；不再强制选到末级
    if (!multiple) {
      commit([item.code])
      return
    }
    if (draft.includes(item.code)) {
      setDraft(draft.filter((c) => c !== item.code))
      return
    }
    if (max && draft.length >= max) {
      void Taro.showToast({ title: `最多选择 ${max} 项`, icon: 'none' })
      return
    }
    setDraft([...draft, item.code])
  }

  const nameOf = (code: string) => labels.current[code] ?? code
  const recents = serverRecent?.length ? serverRecent : topRecent(recent, 3)
  const selectedShown = multiple ? draft : value

  const clearAll = () => {
    setDraft([])
    setKeyword('')
    onChange([])
  }

  const removeDraft = (code: string) => {
    if (!multiple) {
      setDraft([])
      onChange([])
      return
    }
    setDraft(draft.filter((c) => c !== code))
  }

  return (
    <View className="form-field" data-label-rev={labelRev}>
      <Text className="form-field__label">
        {label}
        {required ? <Text className="form-field__req">*</Text> : null}
        {max ? `（最多 ${max}）` : ''}
      </Text>
      <View className="tax-trigger" onClick={openSheet}>
        {value.length ? (
          <View className="tax-trigger__chips">
            {value.slice(0, 6).map((code) => (
              <Text key={code} className="tax-chip tax-chip--on">
                {nameOf(code)}
              </Text>
            ))}
            {value.length > 6 ? <Text className="tax-chip">+{value.length - 6}</Text> : null}
          </View>
        ) : (
          <Text className="tax-trigger__ph">请选择{label}</Text>
        )}
        <Text className="tax-trigger__arrow">›</Text>
      </View>

      {open ? (
        <View className="tax-mask" onClick={() => setOpen(false)}>
          <View className="tax-sheet" onClick={(e) => e.stopPropagation()}>
            <View className="tax-sheet__head">
              <Text className="tax-sheet__title">{label}</Text>
              <View className="tax-sheet__acts">
                <Text className="tax-sheet__clear" onClick={clearAll}>
                  清空
                </Text>
                <Text className="tax-sheet__close" onClick={() => setOpen(false)}>
                  关闭
                </Text>
              </View>
            </View>
            <Text className="tax-sheet__hint">请选择到末级；带「下级」的节点需继续展开</Text>

            {!keyword.trim() && stack.length === 0 && recents.length > 0 ? (
              <View className="tax-recent">
                <Text className="tax-recent__label">最近使用</Text>
                <View className="tax-recent__list">
                  {recents.map((r) => (
                    <Text
                      key={r.code}
                      className={draft.includes(r.code) ? 'tax-chip tax-chip--on' : 'tax-chip'}
                      onClick={() => {
                        labels.current[r.code] = r.name
                        if (!multiple) {
                          commit([r.code])
                          return
                        }
                        if (draft.includes(r.code)) {
                          setDraft(draft.filter((c) => c !== r.code))
                          return
                        }
                        if (max && draft.length >= max) {
                          void Taro.showToast({ title: `最多选择 ${max} 项`, icon: 'none' })
                          return
                        }
                        setDraft([...draft, r.code])
                      }}
                    >
                      {r.name}
                    </Text>
                  ))}
                </View>
              </View>
            ) : null}

            {draft.length > 0 ? (
              <View className="tax-selected">
                <Text className="tax-selected__label">已选 {draft.length} 项</Text>
                <View className="tax-selected__list">
                  {draft.map((code) => (
                    <View key={code} className="tax-chip tax-chip--on tax-selected__chip">
                      <Text className="tax-selected__name">{nameOf(code)}</Text>
                      <Text
                        className="tax-selected__x"
                        onClick={(e) => {
                          e.stopPropagation()
                          removeDraft(code)
                        }}
                      >
                        ×
                      </Text>
                    </View>
                  ))}
                </View>
              </View>
            ) : null}

            {!keyword.trim() ? (
              <View className="tax-crumb">
                <Text className={stack.length ? 'tax-crumb__item' : 'tax-crumb__item tax-crumb__item--on'} onClick={() => back(-1)}>
                  全部
                </Text>
                {stack.map((s, i) => (
                  <View key={s.code} className="tax-crumb__seg">
                    <Text className="tax-crumb__sep">›</Text>
                    <Text
                      className={i === stack.length - 1 ? 'tax-crumb__item tax-crumb__item--on' : 'tax-crumb__item'}
                      onClick={() => back(i)}
                    >
                      {s.name}
                    </Text>
                  </View>
                ))}
              </View>
            ) : null}

            <Input
              className="search-row__input tax-search"
              value={keyword}
              placeholder={searchable ? '搜索' : '搜索名称/编码'}
              onInput={(e) => setKeyword(e.detail.value)}
            />

            <ScrollView scrollY className="tax-list">
              {loading ? <Text className="tax-list__hint">加载中…</Text> : null}
              {!loading && current.length === 0 ? <Text className="tax-list__hint">没有匹配项</Text> : null}
              {current.map((it) => {
                const on = selectedShown.includes(it.code)
                return (
                  <View key={it.code} className="tax-row" onClick={() => pick(it)}>
                    <Text className={on ? 'tax-row__name tax-row__name--on' : 'tax-row__name'}>{it.name}</Text>
                    <View className="tax-row__right">
                      {on && multiple ? <Text className="tax-row__check">✓</Text> : null}
                      {it.has_children ? (
                        <Text
                          className="tax-row__more"
                          onClick={(e) => {
                            e.stopPropagation()
                            void drill(it)
                          }}
                        >
                          下级 ›
                        </Text>
                      ) : null}
                    </View>
                  </View>
                )
              })}
            </ScrollView>

            {multiple ? (
              <View className="tax-sheet__foot">
                <Text className="tax-sheet__count">已选 {draft.length} 项</Text>
                <Text className="btn-primary tax-sheet__ok" onClick={() => commit(draft)}>
                  确定
                </Text>
              </View>
            ) : null}
          </View>
        </View>
      ) : null}
    </View>
  )
}
