import type { ReactNode } from 'react'
import { usePerms } from '../hooks/usePerms'

/**
 * 按钮级权限：无权限时不渲染子节点（可给 fallback 显示禁用态说明）。
 *
 * 用法：
 *   <Can perm="governance:user:restrict"><Button>封禁</Button></Can>
 *   <Can perm={['trade:refund:approve','ops:settings:set']}>…</Can>  // 任一命中即可
 *
 * 后端 requirePerm 仍是唯一权威，这里只避免"点了报 403"的体验问题。
 */
export default function Can({
  perm,
  fallback = null,
  children,
}: {
  perm?: string | string[]
  fallback?: ReactNode
  children: ReactNode
}) {
  const { can, loading } = usePerms()
  if (loading) return null
  return can(perm) ? <>{children}</> : <>{fallback}</>
}
