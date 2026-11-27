import { useCallback, useEffect, useRef, useState } from 'react'

export interface ServerTableResult<T> {
  items: T[]
  total?: number
}

export interface ServerTableOptions {
  /** >0 时对筛选变化做防抖，单位毫秒。 */
  debounceMs?: number
}

/**
 * 统一后台列表加载：分页、总数、加载态、请求取消、可选防抖和手动刷新。
 * fetcher 必须返回 { items, total? }，页面只关心数据映射与操作。
 */
export function useServerTable<T>(
  fetcher: (signal: AbortSignal) => Promise<ServerTableResult<T>>,
  deps: unknown[] = [],
  options: ServerTableOptions = {},
) {
  const [rows, setRows] = useState<T[]>([])
  const [loading, setLoading] = useState(false)
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [error, setError] = useState<Error | null>(null)
  const ctrlRef = useRef<AbortController | null>(null)

  const load = useCallback(async () => {
    ctrlRef.current?.abort()
    const ctrl = new AbortController()
    ctrlRef.current = ctrl
    setLoading(true)
    setError(null)
    try {
      const res = await fetcher(ctrl.signal)
      if (ctrl.signal.aborted) return
      setRows(res.items ?? [])
      setTotal(res.total ?? res.items?.length ?? 0)
    } catch (e) {
      if (ctrl.signal.aborted) return
      setError(e instanceof Error ? e : new Error(String(e)))
    } finally {
      if (ctrlRef.current === ctrl) setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)

  const debounceMs = options.debounceMs ?? 0
  useEffect(() => {
    const timer = debounceMs > 0 ? setTimeout(() => void load(), debounceMs) : undefined
    if (!timer) void load()
    return () => {
      if (timer) clearTimeout(timer)
      ctrlRef.current?.abort()
    }
  }, [load, debounceMs])

  return { rows, loading, total, page, setPage, error, reload: load }
}
