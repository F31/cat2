import { call } from './http'
import type { AdminCard } from './cards'
import type { AdminCert } from './verify'

export interface AdminOrg {
  id: string
  name: string
  nickname: string
  status: number
  realname_status: number
  phone_masked?: string
  real_name?: string
  id_card_masked?: string
  category?: string
  category_label?: string
  region_code?: string
  industry_codes?: string[]
  onboarding_status?: number
  cert_status?: number
  cert_type?: number
  cert_submitted_at?: string
  member_count?: number
  member_pending?: number
  admin_count?: number
  created_at: number
}

export interface AdminOrgMember {
  id: string
  user_id: string
  org_id: string
  role?: string
  is_primary: boolean
  status: number
  reject_reason?: string
}

export interface AdminOrgDetail {
  id: string
  user?: { id: string; nickname: string; status: number; identity_type: number }
  card?: AdminCard
  certs?: AdminCert[]
  members?: AdminOrgMember[]
  admins?: Array<{ org_id: string; user_id: string; status: number }>
}

export const orgsApi = {
  orgs(f: { q?: string; category?: string; status?: number; limit?: number } = {}, signal?: AbortSignal) {
    const qs = new URLSearchParams()
    Object.entries(f).forEach(([k, v]) => {
      if (v !== undefined && v !== null && v !== '') qs.set(k, String(v))
    })
    return call<{ items: AdminOrg[]; total: number }>('GET', `/admin/v1/orgs?${qs.toString()}`, undefined, undefined, signal)
  },
  orgDetail(id: string) {
    return call<AdminOrgDetail>('GET', `/admin/v1/orgs/${id}`)
  },
  orgMembers(id: string) {
    return call<{ items: AdminOrgMember[] }>('GET', `/admin/v1/orgs/${id}/members`)
  },
  addOrgMember(id: string, body: { user_id: string; role?: string; proof_file_ids?: number[] }) {
    return call<AdminOrgMember>('POST', `/admin/v1/orgs/${id}/members`, body)
  },
  removeOrgMember(id: string, userId: string) {
    return call<{ removed: boolean }>('DELETE', `/admin/v1/orgs/${id}/members/${userId}`)
  },
  orgAdmins(id: string) {
    return call<{ items: Array<{ org_id: string; user_id: string; status: number }> }>('GET', `/admin/v1/orgs/${id}/admins`)
  },
  submitOrgCert(
    id: string,
    body: { cert_type: number; agreed: boolean; material_file_ids: number[]; extra?: Record<string, string> },
  ) {
    return call<AdminCert>('POST', `/admin/v1/orgs/${id}/certifications`, body)
  },
}
