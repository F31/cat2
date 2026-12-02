import type { ReactNode } from 'react'
import { useLocation } from 'react-router-dom'
import Forbidden from './Forbidden'
import { allowedPath, useAdminMenus } from '../hooks/useAdminMenus'

/**
 * 路由级权限守卫：以「服务端过滤后的菜单」为权限视图。
 *
 * - 菜单加载中：显示占位，避免先闪一个 403；
 * - 菜单加载失败：放行（后端 requirePerm 仍是权威），由 AdminLayout 提示重试；
 * - 命中无权限：渲染统一 403 页，而不是空白页面或后端 403 的空表格。
 */
export default function RequirePerm({ children }: { children: ReactNode }) {
  const { pathname } = useLocation()
  const { items, loading, error } = useAdminMenus()
  if (loading && items.length === 0) {
    return <div style={{ padding: 48, color: '#8a8177' }}>加载中…</div>
  }
  if (!error && items.length > 0 && !allowedPath(items, pathname)) {
    return <Forbidden path={pathname} />
  }
  return <>{children}</>
}
