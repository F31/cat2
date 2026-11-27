import { useCallback, useEffect, useState } from 'react'

export interface ServerTableResult<T> {
  items: T[]
  total?: number
}

/**
 * 统一后台列表加载：分页、总数、加载态、错误提示和手动刷新。
 * fetcher 必须返回 { items, total? }，页面只关心数据映射与操作。
 */
export function useServerTable<T>(fetcher: () => Promise<ServerTableResult<T>>, deps: unknown[] = []) {
  const [rows, setRows] = useState<T[]>([])
  const [loading, setLoading] = useState(false)
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [error, setError] = useState<Error | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const res = await fetcher()
      setRows(res.items ?? [])
      setTotal(res.total ?? res.items?.length ?? 0)
    } catch (e) {
      setError(e instanceof Error ? e : new Error(String(e)))
    } finally {
      setLoading(false)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)

  useEffect(() => {
    void load()
  }, [load])

  return { rows, loading, total, page, setPage, error, reload: load }
}
