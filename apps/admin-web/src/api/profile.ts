import { call } from './http'

export interface AdminIdentityChange {
  id: string
  user_id: string
  user_name?: string
  from_type: number
  to_type: number
  status: number
  reason?: string
  /** identity=身份切换；org_name=认证企业改名 */
  kind?: string
  to_name?: string
  created_at?: string
}

export const profileApi = {
  identityChanges(status = 0) {
    return call<{ items: AdminIdentityChange[] }>('GET', `/admin/v1/profile/identity-changes?status=${status}&limit=100`)
  },
  reviewIdentityChange(id: string, pass: boolean, reason = '') {
    return call<{ reviewed: boolean }>('POST', `/admin/v1/profile/identity-changes/${id}/review`, { pass, reason })
  },
}
