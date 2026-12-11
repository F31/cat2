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

export interface AdminOnboarding {
  id: string
  user_id: string
  identity_type: number
  name?: string
  avatar_file_id?: string
  org_name?: string
  license_file_ids?: string[]
  status: number
  reject_reason?: string
  created_at?: string
  // V2.6 入驻字段（人工审核用）
  region_code?: string
  industry_codes?: string[]
  need_codes?: string[]
  identity_tag?: string
  org_type_code?: string
  main_delivery?: string
  intro?: string
  // OCR 营业执照识别结果（审核辅助）
  ocr?: Record<string, string>
  credit_code?: string
}

export const profileApi = {
  identityChanges(status = 0) {
    return call<{ items: AdminIdentityChange[] }>('GET', `/admin/v1/profile/identity-changes?status=${status}&limit=100`)
  },
  reviewIdentityChange(id: string, pass: boolean, reason = '') {
    return call<{ reviewed: boolean }>('POST', `/admin/v1/profile/identity-changes/${id}/review`, { pass, reason })
  },
  /** 入驻审核：个人核姓名+头像；组织核营业执照/资质 */
  onboardings(status = 0) {
    return call<{ items: AdminOnboarding[] }>('GET', `/admin/v1/onboardings?status=${status}&limit=100`)
  },
  /** 撤销已通过的入驻：账号回到未入驻，需要重新提交 */
  revokeOnboarding(id: string, reason: string) {
    return call<{ revoked: boolean }>('POST', `/admin/v1/onboardings/${id}/revoke`, { reason })
  },
  reviewOnboarding(id: string, pass: boolean, reason = '') {
    return call<{ reviewed: boolean }>('POST', `/admin/v1/onboardings/${id}/decide`, { pass, reason })
  },
}
