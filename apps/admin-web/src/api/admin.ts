import type { adminComponents } from '@catcube/api-client'
import { ApiError, call, type Envelope } from './http'
import { ordersApi } from './orders'
import { mediaApi } from './media'
import { usersApi } from './users'
import { contentsApi, type AdminContent } from './contents'
import { settingsApi } from './settings'
import { circlesApi } from './circles'
import { cubesApi } from './cubes'
import { channelsApi } from './channels'
import { membershipApi } from './membership'
import { verifyApi, type AdminCert } from './verify'
import { feedbackApi } from './feedback'
import { reviewsApi } from './reviews'
import { rbacApi } from './rbac'
import { menuApi } from './menu'
import { authApi } from './auth'
import { aiApi } from './ai'
import { cardsApi } from './cards'
import { orgsApi } from './orgs'
import { dictApi } from './dict'
import { noticesApi } from './notices'
import { systemApi } from './system'
import { opsApi } from './ops'

export type { AdminUser } from './users'
export type { AdminContent } from './contents'
export type { SettingItem, FeatureFlag } from './settings'
export type { AdminCircle } from './circles'
export type { AdminCube, AdminCubeProject } from './cubes'
export type {
  ChannelOperatorRow,
  ChannelSettlementRow,
  ChannelFees,
  ChannelGuaranteeRow,
} from './channels'
export type { AdminMember } from './membership'
export type { AdminCert, RealnameDetail } from './verify'
export type { FeedbackItem } from './feedback'
export type { ReviewTask, ReviewDetail, ReviewMetrics, ReviewSuggestion } from './reviews'
export type { AdminMenu } from './menu'
export type { AiPrompt, AiUsage } from './ai'
export type { AdminCard } from './cards'
export type { AdminOrg, AdminOrgMember, AdminOrgDetail } from './orgs'
export type { DictSubjectType, DictOption } from './dict'
export type { NoticeTemplate } from './notices'
export type { AuditEntry, DeadLetter } from './ops'

export type { AdminOrder } from './orders'
export { ApiError } from './http'

// DTO 由契约生成（contracts/openapi/admin.yaml → make gen），避免前后端漂移。
type Schemas = adminComponents['schemas']
type Req<K extends keyof Schemas, F extends keyof Schemas[K]> = Required<Pick<Schemas[K], F>>

export interface AdminProductInput {
  owner_id: string
  title: string
  region_code?: string
  industry_codes?: string[]
  need_codes?: string[]
  offer_codes?: string[]
  fields?: Record<string, unknown>
}











export const adminApi = {
  ...ordersApi,
  ...mediaApi,
  ...usersApi,
  ...contentsApi,
  ...settingsApi,
  ...circlesApi,
  ...cubesApi,
  ...channelsApi,
  ...membershipApi,
  ...verifyApi,
  ...feedbackApi,
  ...reviewsApi,
  ...rbacApi,
  ...menuApi,
  ...authApi,
  ...aiApi,
  ...cardsApi,
  ...orgsApi,
  ...dictApi,
  ...noticesApi,
  ...systemApi,
  ...opsApi,


  createUser(body: {
    nickname: string
    phone: string
    identity_type: number
    real_name?: string
    id_card_no?: string
    region_code?: string
  }) {
    return call<{ id: string }>('POST', '/admin/v1/users', body)
  },
  updateUser(id: string, body: {
    nickname: string
    phone?: string
    identity_type: number
    real_name?: string
    id_card_no?: string
    region_code?: string
  }) {
    return call<{ id: string }>('PUT', `/admin/v1/users/${id}`, body)
  },
  deleteUser(id: string) {
    return call<{ deleted: boolean }>('DELETE', `/admin/v1/users/${id}`)
  },







  createProduct(body: AdminProductInput) {
    return call<AdminContent & { fields?: Record<string, unknown> }>('POST', '/admin/v1/products', body)
  },










  // ---- 字典 / 画像字段模板 ----

  profileTemplates() {
    return call<{ items: ProfileTemplate[]; field_pool: FieldDef[] }>('GET', '/admin/v1/profile-templates')
  },



  // ---- 猫立方 / 圈子管理 ----












}





export interface FieldDef {
  field: string
  label: string
  value_type: string
}

export interface ProfileTemplate {
  code: string
  name: string
  fields: Array<{ field: string; label: string; value_type: string; required: boolean; sort: number }>
}












