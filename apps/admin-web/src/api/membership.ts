import type { adminComponents } from '@catcube/api-client'
import { call } from './http'

type Schemas = adminComponents['schemas']
type Req<K extends keyof Schemas, F extends keyof Schemas[K]> = Required<Pick<Schemas[K], F>>

export type AdminMember = Req<'AdminMember', 'user_id' | 'level' | 'status' | 'started_at' | 'expires_at'>

export const membershipApi = {
  members(params: { level?: number; status?: number } = {}) {
    const qs = new URLSearchParams()
    if (params.level !== undefined) qs.set('level', String(params.level))
    if (params.status !== undefined) qs.set('status', String(params.status))
    qs.set('limit', '100')
    return call<{ items: AdminMember[] }>('GET', `/admin/v1/members?${qs.toString()}`)
  },
  forceRemoveSub(masterId: string, subUserId: string, reason: string) {
    return call<{ removed: boolean }>('POST', '/admin/v1/memberships/sub-accounts/remove', {
      master_id: masterId,
      sub_user_id: subUserId,
      reason,
    })
  },
  adjustMember(userId: string, level: number, reason: string, expireAt?: string, reviewToken?: string) {
    return call<{ adjusted: boolean }>(
      'POST',
      `/admin/v1/memberships/${userId}/adjust`,
      { level, expire_at: expireAt, reason },
      reviewToken ? { 'X-Review-Token': reviewToken } : undefined,
    )
  },
  transferMaster(userId: string, toUserId: string, reason: string) {
    return call<{ transferred: boolean; sub_accounts_moved: number }>(
      'POST',
      `/admin/v1/memberships/${userId}/transfer-master`,
      { to_user_id: toUserId, reason },
    )
  },
}
