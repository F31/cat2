import { call } from './http'

export interface AdminMenu {
  key: string
  label: string
  path: string
  module: string
  parent_key?: string
  group?: string
  group_label?: string
  group_order?: number
  order?: number
}

export const menuApi = {
  menus(group?: string) {
    const qs = group ? `?group=${encodeURIComponent(group)}` : ''
    return call<{ items: AdminMenu[]; groups?: Array<{ key: string; label: string; order: number }> }>(
      'GET',
      `/admin/v1/menus${qs}`,
    )
  },
  me() {
    // perms：当前账号的权限点（超管为全部），供按钮级权限判定
    return call<{
      user_id: string
      nickname: string
      super: boolean
      roles: Array<{ code: string; name: string }>
      perms: string[]
    }>('GET', '/admin/v1/me')
  },
}
