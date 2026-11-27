import { call } from './http'

export interface AdminCard {
  user_id: string
  subject_type_code?: string
  org_type_code?: string
  identity_type: number
  name: string
  avatar_file_id?: string
  region_code?: string
  industry_codes?: string[]
  need_codes?: string[]
  offer_codes?: string[]
  advantage_field?: string
  background?: string
  target_customers?: string
  target_channels?: string
  core_strength?: string
  org_honor?: string
  org_delivery?: string
  company?: string
  job_title?: string
  association?: string
  identity_tag?: string
  intro?: string
  profile_tier: number
  has_contact: boolean
}

export const cardsApi = {
  adminCard(id: string) {
    return call<AdminCard>('GET', `/admin/v1/users/${id}/card`)
  },
  adminUpdateOrgCard(
    id: string,
    body: {
      org_type_code: string
      name: string
      region_code: string
      industry_codes: string[]
      need_codes: string[]
      offer_codes: string[]
      core_strength: string
      org_honor?: string
      org_delivery?: string
      company?: string
      job_title?: string
      association?: string
      identity_tag?: string
      intro: string
    },
  ) {
    return call<AdminCard>('PUT', `/admin/v1/users/${id}/card`, body)
  },
}
