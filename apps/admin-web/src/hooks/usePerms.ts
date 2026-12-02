import { useEffect, useState } from 'react'
import { adminApi } from '../api/admin'

export interface AdminMe {
  user_id: string
  nickname: string
  super: boolean
  roles: Array<{ code: string; name: string }>
  perms: string[]
}

let cache: AdminMe | null = null
let inflight: Promise<AdminMe> | null = null
const listeners = new Set<() => void>()

function notify(): void {
  for (const fn of listeners) fn()
}

export function resetAdminMe(): void {
  cache = null
  inflight = null
}

function fetchMe(): Promise<AdminMe> {
  if (cache) return Promise.resolve(cache)
  if (!inflight) {
    inflight = adminApi
      .me()
      .then((res) => {
        cache = { ...res, perms: Array.isArray(res.perms) ? res.perms : [] }
        notify()
        return cache
      })
      .finally(() => {
        inflight = null
      })
  }
  return inflight
}

/**
 * 后台当前账号的权限点（来自 /admin/v1/me 的 perms，超管返回全部）。
 *
 * 用途：按钮级权限——只读角色能看到列表，但不渲染"封禁/退款/保存"等操作。
 * 注意：前端隐藏按钮只是体验，后端 requirePerm 仍是唯一权威。
 */
export function usePerms(): {
  perms: Set<string>
  isSuper: boolean
  loading: boolean
  can: (perm?: string | string[]) => boolean
} {
  const [me, setMe] = useState<AdminMe | null>(cache)
  const [loading, setLoading] = useState(() => !cache)

  useEffect(() => {
    let alive = true
    if (cache) {
      setMe(cache)
      setLoading(false)
    } else {
      fetchMe()
        .then((v) => {
          if (alive) setMe(v)
        })
        .catch(() => undefined)
        .finally(() => {
          if (alive) setLoading(false)
        })
    }
    const onUpdate = () => setMe(cache)
    listeners.add(onUpdate)
    return () => {
      alive = false
      listeners.delete(onUpdate)
    }
  }, [])

  const perms = new Set(me?.perms ?? [])
  const isSuper = Boolean(me?.super)
  const can = (perm?: string | string[]): boolean => {
    if (!perm) return true
    if (isSuper) return true
    const list = Array.isArray(perm) ? perm : [perm]
    return list.some((p) => perms.has(p))
  }
  return { perms, isSuper, loading, can }
}
