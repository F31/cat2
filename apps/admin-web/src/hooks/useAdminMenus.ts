import { useCallback, useEffect, useState } from 'react'
import { adminApi, type AdminMenu } from '../api/admin'

// 后台菜单即权限视图：服务端按角色的 perm 过滤后返回（rbac.ModuleVisible），
// 因此前端用「菜单里有没有这个 path」做路由级守卫，与后端 requirePerm 一致。
let cache: AdminMenu[] | null = null
let inflight: Promise<AdminMenu[]> | null = null

export function resetAdminMenus(): void {
  cache = null
  inflight = null
}

function fetchMenus(): Promise<AdminMenu[]> {
  if (cache) return Promise.resolve(cache)
  if (!inflight) {
    inflight = adminApi
      .menus()
      .then((res) => {
        cache = res.items ?? []
        return cache
      })
      .finally(() => {
        inflight = null
      })
  }
  return inflight
}

export interface AdminMenusState {
  items: AdminMenu[]
  loading: boolean
  error: Error | null
  reload: () => void
}

export function useAdminMenus(): AdminMenusState {
  const [items, setItems] = useState<AdminMenu[]>(() => cache ?? [])
  const [loading, setLoading] = useState(() => !cache)
  const [error, setError] = useState<Error | null>(null)

  const load = useCallback(() => {
    setLoading(true)
    setError(null)
    fetchMenus()
      .then((list) => setItems(list))
      .catch((e: unknown) => setError(e instanceof Error ? e : new Error(String(e))))
      .finally(() => setLoading(false))
  }, [])

  useEffect(() => {
    if (cache) {
      setItems(cache)
      setLoading(false)
      return
    }
    load()
  }, [load])

  const reload = useCallback(() => {
    resetAdminMenus()
    load()
  }, [load])

  return { items, loading, error, reload }
}

// ALWAYS_ALLOW 无菜单项但登录后即可访问的页面：
// - /dashboard：首页不占菜单
// - /verify-*：认证审核的旧入口，等价于菜单里的 /verify-personal（后端同样校验 perm）
const ALWAYS_ALLOW = [
  '/dashboard',
  '/verify-certs',
  '/verify-person',
  '/verify-person-org',
  '/verify-enterprise',
  '/verify-institution',
]

/** allowedPath 判断当前登录账号能否访问该路由（依据服务端过滤后的菜单）。 */
export function allowedPath(items: AdminMenu[], pathname: string): boolean {
  if (ALWAYS_ALLOW.some((p) => pathname === p || pathname.startsWith(`${p}/`))) return true
  return items.some(
    (i) =>
      i.path &&
      !i.path.startsWith('/m/') &&
      (pathname === i.path || pathname.startsWith(`${i.path}/`)),
  )
}
