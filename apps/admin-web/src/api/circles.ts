import { call } from './http'

export interface AdminCircle {
  id: string
  name: string
  type: number
  status: number
  owner_user_id: string
  member_count: number
  region_code?: string
  created_at: number
  prev_status?: number
}

export const circlesApi = {
  circles(q?: string, status?: number) {
    const qs = new URLSearchParams()
    if (q) qs.set('q', q)
    if (status != null) qs.set('status', String(status))
    qs.set('limit', '100')
    return call<{ items: AdminCircle[] }>('GET', `/admin/v1/circles?${qs.toString()}`)
  },
  batchCircleStatus(action: 'ban' | 'archive' | 'unban' | 'restore', ids: string[], reason: string) {
    return call<{ items: Array<{ id: string; ok: boolean; before?: number; after?: number; error?: string }>; succeeded: number; failed: number }>(
      'POST',
      '/admin/v1/circles/batch',
      { action, ids, reason },
    )
  },
  circleStats(days = 30) {
    return call<{
      days: number
      new_total: number
      new_permanent: number
      new_temporary: number
      active_circles: number
      members_total: number
      demands_total: number
      demand_valid_rate: number
      member_trend: Array<{ date: string; new_members: number }>
    }>('GET', `/admin/v1/circles/stats?days=${days}`)
  },
  circleDetail(id: string) {
    return call<{
      circle: {
        id: string
        name: string
        intro: string
        type: number
        status: number
        owner_user_id: string
        member_count: number
        region_code?: string
        created_at: number
        end_at?: number
      }
      owner_name: string
      members: Array<{ user_id: string; nickname: string; joined_via: number; joined_at: number }>
      demands: Array<{ id: string; author_id: string; author_name: string; title: string; content: string; status: number; created_at: number }>
      feeds: Array<{ id: string; author_id: string; author_name: string; text: string; is_announcement: boolean; status: number; created_at: number }>
      mounts: Array<{ id: string; item_ref: string; item_title?: string; mount_type: number; approval_status: number; status: number; created_at: number }>
    }>('GET', `/admin/v1/circles/${id}`)
  },
  removeCircleContent(circleId: string, kind: 'demands' | 'feeds' | 'mounts', itemId: string, reason: string) {
    return call<{ removed: boolean }>('POST', `/admin/v1/circles/${circleId}/${kind}/${itemId}/remove`, { reason })
  },
}
