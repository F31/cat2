import Taro from '@tarojs/taro'
import { api } from './request'

// 字典名称批量缓存：首屏列表会把整屏的编码集中起来，按维度合并成一次请求。
//
// 背景：原实现（useDictName / useRegionName）每个 code 发一次请求，一张卡有区域 + 多个
// 行业 + 需求/供给标签；20 张卡的广场页首屏可达 40~80 个请求，而微信端并发上限 10，
// 其余排队 → 标签分批"跳出来"。这里改成"按维度微批 + 进程内 + 本地存储缓存"。

const BATCH_DELAY_MS = 40
const MAX_CODES_PER_REQ = 200
const STORAGE_PREFIX = 'dict.names.'

const cache = new Map<string, Map<string, string>>() // dimension -> code -> name
const loading = new Map<string, Promise<void>>() // dimension -> 进行中的加载
const queued = new Map<string, Set<string>>() // dimension -> 待解析编码
const timers = new Map<string, ReturnType<typeof setTimeout>>()
const listeners = new Map<string, Set<() => void>>()
const hydrated = new Set<string>()

function dimMap(dimension: string): Map<string, string> {
  let m = cache.get(dimension)
  if (!m) {
    m = new Map()
    cache.set(dimension, m)
  }
  return m
}

function hydrate(dimension: string): void {
  if (hydrated.has(dimension)) return
  hydrated.add(dimension)
  try {
    const raw = Taro.getStorageSync(STORAGE_PREFIX + dimension) as Record<string, string> | ''
    if (raw && typeof raw === 'object') {
      const m = dimMap(dimension)
      for (const [k, v] of Object.entries(raw)) {
        if (typeof v === 'string' && v && !m.has(k)) m.set(k, v)
      }
    }
  } catch {
    // 存储不可用（隐私模式/超额）时退化为纯内存缓存
  }
}

function persist(dimension: string): void {
  try {
    Taro.setStorageSync(STORAGE_PREFIX + dimension, Object.fromEntries(dimMap(dimension)))
  } catch {
    // 忽略：缓存写失败不影响展示
  }
}

function notify(dimension: string): void {
  const set = listeners.get(dimension)
  if (!set) return
  for (const fn of set) {
    try {
      fn()
    } catch {
      // 单个订阅者异常不影响其它组件
    }
  }
}

// flush 把该维度排队的编码合并成一次请求。
function flush(dimension: string): void {
  timers.delete(dimension)
  const pending = queued.get(dimension)
  queued.delete(dimension)
  if (!pending || pending.size === 0) return
  const codes = [...pending].slice(0, MAX_CODES_PER_REQ)
  const run = api
    .dictNames(dimension, codes)
    .then((res) => {
      const m = dimMap(dimension)
      for (const [code, name] of Object.entries(res.names ?? {})) {
        if (name) m.set(code, name)
      }
      persist(dimension)
      notify(dimension)
    })
    .catch(() => {
      // 失败不写缓存：下次访问会重试，避免把"空名称"固化下来
    })
    .finally(() => {
      loading.delete(dimension)
      // 期间又进来新编码：再排一轮
      if ((queued.get(dimension)?.size ?? 0) > 0) schedule(dimension)
    })
  loading.set(dimension, run)
}

function schedule(dimension: string): void {
  if (timers.has(dimension)) return
  timers.set(
    dimension,
    setTimeout(() => flush(dimension), BATCH_DELAY_MS),
  )
}

// ensure 注册需要解析的编码（已缓存/已在队列的会被跳过）。
export function ensureDictNames(dimension: string, codes: (string | undefined)[]): void {
  if (!dimension) return
  hydrate(dimension)
  const m = dimMap(dimension)
  let dirty = false
  let set = queued.get(dimension)
  for (const code of codes) {
    if (!code || m.has(code)) continue
    if (!set) {
      set = new Set()
      queued.set(dimension, set)
    }
    if (set.has(code)) continue
    set.add(code)
    dirty = true
  }
  if (dirty) schedule(dimension)
}

// lookupDictName 同步读缓存（未命中返回空串；命中后组件会通过订阅重渲染）。
export function lookupDictName(dimension: string, code?: string): string {
  if (!dimension || !code) return ''
  hydrate(dimension)
  return dimMap(dimension).get(code) ?? ''
}

// subscribeDict 订阅某维度缓存更新，返回取消订阅函数。
export function subscribeDict(dimension: string, fn: () => void): () => void {
  let set = listeners.get(dimension)
  if (!set) {
    set = new Set()
    listeners.set(dimension, set)
  }
  set.add(fn)
  return () => {
    set?.delete(fn)
    if (set && set.size === 0) listeners.delete(dimension)
  }
}

// 供测试/调试：清空缓存。
export function clearDictCache(): void {
  cache.clear()
  queued.clear()
  hydrated.clear()
  for (const t of timers.values()) clearTimeout(t)
  timers.clear()
}
