import type { adminComponents } from '@catcube/api-client'
import { call } from './http'

type Schemas = adminComponents['schemas']
type Req<K extends keyof Schemas, F extends keyof Schemas[K]> = Required<Pick<Schemas[K], F>>

export type AdminUser = Req<'AdminUser', 'id' | 'nickname' | 'status' | 'identity_type' | 'realname_status' | 'phone_masked' | 'created_at'>

export interface GovernanceUser {
  id: string
  nickname: string
  status: number
  identity_type: number
  realname_status: number
  real_name?: string
  id_card_masked?: string
  region_code?: string
  industry_codes?: string[]
  created_at: number
  member_level: number
  member_active: boolean
}

export const usersApi = {
  users(params: { status?: number; q?: string; limit?: number } = {}) {
    const qs = new URLSearchParams()
    if (params.status !== undefined) qs.set('status', String(params.status))
    if (params.q) qs.set('q', params.q)
    qs.set('limit', String(params.limit ?? 100))
    return call<{ items: AdminUser[] }>('GET', `/admin/v1/users?${qs.toString()}`)
  },
  usersBrief(ids: string[]) {
    return call<{ items: Array<AdminUser & { real_name?: string; phone_masked?: string }> }>(
      'POST',
      '/admin/v1/users/brief',
      { ids },
    )
  },
  userDetail(id: string) {
    return call<AdminUser & { real_name?: string; phone_masked?: string }>('GET', `/admin/v1/users/${id}`)
  },
  banUser(id: string, reason: string) {
    return call<{ status: number }>('POST', `/admin/v1/users/${id}/ban`, { reason })
  },
  unbanUser(id: string) {
    return call<{ status: number }>('POST', `/admin/v1/users/${id}/unban`)
  },
  governanceUsers(
    f: { q?: string; phone?: string; status?: string; realname?: string; level?: string; from?: string; to?: string; limit?: number; offset?: number },
    signal?: AbortSignal,
  ) {
    const qs = new URLSearchParams()
    Object.entries(f).forEach(([k, v]) => {
      if (v !== undefined && v !== null && v !== '') qs.set(k, String(v))
    })
    return call<{ items: GovernanceUser[] }>('GET', `/admin/v1/governance/users?${qs.toString()}`, undefined, undefined, signal)
  },
  restrictUser(id: string, days: number, reason: string) {
    return call<{ restricted: boolean; days: number }>('POST', `/admin/v1/users/${id}/restrict`, { days, reason })
  },
  user360(id: string) {
    return call<{ user_id: string; sections: Record<string, Record<string, unknown>> }>('GET', `/admin/v1/users/${id}/360`)
  },
}
