import { useEffect, useState } from 'react'
import { adminApi } from '../api/admin'

export interface OwnerBrief {
  name: string
  phone: string
}

const FALLBACK = (id: string): OwnerBrief => ({ name: id, phone: '—' })

/**
 * 批量取后台列表的归属人摘要（姓名/脱敏手机号）。
 *
 * 修复两个问题（F-4）：
 * 1. 原先在列表 fetcher 里串行 await，翻页延迟翻倍 → 现在独立 effect，列表先渲染；
 * 2. 原先 setOwnerInfo 写在 fetcher 里、不受 signal 保护，快速翻页时旧请求会覆盖新页，
 *    导致姓名/电话错配到别的行 → 现在按 ids 的 key 变化重新拉取，并在 cleanup 中 abort，
 *    旧请求返回后不再写状态。
 */
export function useOwnerBriefs(ids: (string | undefined | null)[]): Record<string, OwnerBrief> {
  const unique = Array.from(new Set(ids.filter((v): v is string => Boolean(v)))).sort()
  const key = unique.join(',')
  const [map, setMap] = useState<Record<string, OwnerBrief>>({})

  useEffect(() => {
    const list = key ? key.split(',') : []
    if (list.length === 0) {
      setMap({})
      return
    }
    const ctrl = new AbortController()
    adminApi
      .usersBrief(list)
      .then((res) => {
        if (ctrl.signal.aborted) return
        const byId = new Map((res.items ?? []).map((u) => [u.id, u]))
        const next: Record<string, OwnerBrief> = {}
        for (const id of list) {
          const u = byId.get(id)
          next[id] = u
            ? { name: u.real_name || u.nickname || id, phone: u.phone_masked || '未绑定' }
            : FALLBACK(id)
        }
        setMap(next)
      })
      .catch(() => undefined)
    return () => ctrl.abort()
  }, [key])

  return map
}
