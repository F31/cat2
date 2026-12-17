// 猫平方认证类型注册表：字段、文案、身份范围、审核方、目标组织规则集中定义。
// 页面只按注册表渲染，不再在各处枚举认证类型。

export interface CertFieldDef {
  key: string
  label: string
  required?: boolean
  placeholder: string
}

export interface CertDefinition {
  type: number
  /** 认证中心卡片标题 */
  title: string
  /** 通用名称（页头/认证记录） */
  label: string
  /** 卡片描述 */
  desc: string
  /** 表单顶部提示 */
  hint: string
  icon: string
  path?: string
  order: number
  /** 可申请该认证的入驻身份：1 个人 / 2 组织 */
  identityTypes: number[]
  /** 默认分区；组织身份的实名认证自动归入组织认证 */
  section: 'personal' | 'org'
  enabled: boolean
  fields: CertFieldDef[]
  /** 需要选择目标/关联组织 */
  requiresTarget?: 'personalOrg' | 'orgRelation'
  targetLabel?: string
  targetHint?: string
  /** 认证记录里目标组织的展示名称 */
  targetOrgNameLabel?: string
  eligibleOrgOnly?: boolean
  excludeSelfTarget?: boolean
  /** 提交时附带当前实名姓名 */
  carriesRealName?: boolean
  reviewer: 'platform' | 'org'
  submitLabel: string
}

export const CERT_DEFINITIONS: CertDefinition[] = [
  {
    type: 1,
    title: '实名认证',
    label: '实名认证',
    desc: '姓名 + 身份证号',
    hint: '',
    icon: '证',
    path: '/pages/verify/person',
    order: 1,
    identityTypes: [1, 2],
    section: 'personal',
    enabled: true,
    fields: [],
    reviewer: 'platform',
    submitLabel: '提交审核',
  },
  {
    type: 2,
    title: '个人认证',
    label: '个人资质认证',
    desc: '个人身份与标签（5.7）',
    hint: '上传专业资质/证书图片（≤3），并填写个人身份信息，平台审核 1-3 个工作日',
    icon: '人',
    path: '/pages/verify/qualification',
    order: 2,
    identityTypes: [1],
    section: 'personal',
    enabled: true,
    fields: [
      { key: 'identity_label', label: '个人身份 / 标签', required: true, placeholder: '如：产业投资人 / 园区招商' },
      { key: 'industry', label: '所属行业', required: true, placeholder: '如：智能制造' },
      { key: 'intro', label: '个人简介', placeholder: '选填，个人经历与专长' },
    ],
    carriesRealName: true,
    reviewer: 'platform',
    submitLabel: '平台审核',
  },
  {
    type: 3,
    title: '个人组织认证',
    label: '个人组织认证',
    desc: '组织与职务，可多条；认证由所属组织管理员审核',
    hint: '目标组织须已入驻猫平方；上传任职证明（≤3），由该组织管理员审核',
    icon: '关',
    path: '/pages/verify/person-enterprise',
    order: 3,
    identityTypes: [1],
    section: 'org',
    enabled: true,
    fields: [
      { key: 'position', label: '企业内职务', required: true, placeholder: '如：副总经理 / 采购总监' },
      { key: 'proof', label: '任职说明', placeholder: '选填，说明任职情况' },
    ],
    requiresTarget: 'personalOrg',
    targetLabel: '目标组织',
    targetHint: '按组织名称搜索并选择；目标组织须已入驻猫平方。',
    targetOrgNameLabel: '所属组织',
    eligibleOrgOnly: true,
    carriesRealName: true,
    reviewer: 'org',
    submitLabel: '企业审核',
  },
  {
    type: 4,
    title: '企业认证',
    label: '企业认证',
    desc: '营业执照、法定代表人身份证等；平台审核',
    hint: '填写企业信息并上传营业执照、法人身份证（≤3），平台审核',
    icon: '企',
    path: '/pages/verify/enterprise',
    order: 4,
    identityTypes: [2],
    section: 'org',
    enabled: false,
    fields: [
      { key: 'company_name', label: '企业名称', required: true, placeholder: '与营业执照一致的企业全称' },
      { key: 'credit_code', label: '统一社会信用代码', required: true, placeholder: '18 位统一社会信用代码' },
      { key: 'legal_person', label: '法定代表人', required: true, placeholder: '营业执照上的法定代表人' },
      { key: 'contact', label: '联系人', placeholder: '选填，姓名 / 电话' },
    ],
    reviewer: 'platform',
    submitLabel: '平台审核',
  },
  {
    type: 5,
    title: '机构认证',
    label: '机构认证',
    desc: '机构证件/批文、负责人身份证明等；平台审核',
    hint: '填写机构信息并上传证件/批文、负责人身份证明、授权书（≤3），平台审核',
    icon: '机',
    path: '/pages/verify/institution',
    order: 5,
    identityTypes: [2],
    section: 'org',
    enabled: false,
    fields: [
      { key: 'org_name', label: '机构名称', required: true, placeholder: '与登记证书一致的全称' },
      { key: 'org_type', label: '机构类型', required: true, placeholder: '商协会 / 校友会 / 高校科研 / 服务机构' },
      { key: 'reg_no', label: '登记证号 / 批文号', required: true, placeholder: '登记证书或批准文件编号' },
      { key: 'legal_person', label: '负责人', required: true, placeholder: '机构负责人姓名' },
      { key: 'contact', label: '联系人', placeholder: '选填，姓名 / 电话' },
    ],
    reviewer: 'platform',
    submitLabel: '平台审核',
  },
  {
    type: 6,
    title: '组织关系认证',
    label: '组织关系认证',
    desc: '申请认证与其它组织的关系；审核并批准加入本组织的个人申请 / 组织申请',
    hint: '主体组织固定为当前组织账号；关联组织须为入驻用户；上传关系证明（≤3），由关联组织管理员确认。有效期可留空（长期）',
    icon: '关',
    path: '/pages/verify/org-relation',
    order: 6,
    identityTypes: [2],
    section: 'org',
    enabled: true,
    fields: [
      { key: 'relation_label', label: '关系名称', required: true, placeholder: '如：××协会 理事单位' },
      { key: 'valid_until', label: '有效期（选填）', placeholder: 'YYYY-MM-DD，留空为长期' },
    ],
    requiresTarget: 'orgRelation',
    targetLabel: '关联组织（审核方）',
    targetHint: '按组织名称搜索并选择；关联组织须为入驻用户，由它的管理员确认这条关系。',
    targetOrgNameLabel: '关联组织',
    excludeSelfTarget: true,
    reviewer: 'org',
    submitLabel: '关联组织审核',
  },
]

const BY_TYPE = new Map(CERT_DEFINITIONS.map((d) => [d.type, d]))

export function certDefinition(type: number): CertDefinition | undefined {
  return BY_TYPE.get(type)
}

export function certLabel(type: number): string {
  return certDefinition(type)?.label || `类型 ${type}`
}

export function certTitle(type: number): string {
  return certDefinition(type)?.title || certLabel(type)
}

export function certHint(type: number): string {
  return certDefinition(type)?.hint || ''
}

export function certFields(type: number): CertFieldDef[] {
  return certDefinition(type)?.fields || []
}

/** 某入驻身份可见的认证卡片，按注册顺序排列。 */
export function certRows(identityType: number): Array<{
  type: number
  title: string
  desc: string
  icon: string
  path: string
  section: 'personal' | 'org'
  types: number[]
}> {
  return CERT_DEFINITIONS
    .filter((d) => d.enabled && d.identityTypes.includes(identityType) && !!d.path)
    .sort((a, b) => a.order - b.order)
    .map((d) => ({
      type: d.type,
      title: d.title,
      desc: d.desc,
      icon: d.icon,
      path: d.path as string,
      // 组织身份页面不出现“个人认证”分区：实名认证归入组织认证。
      section: identityType === 2 ? 'org' : d.section,
      types: d.type === 3 || d.type === 6 ? [d.type] : [d.type],
    }))
}

/** 认证中心分区（企业用户没有个人认证分区）。 */
export function certSections(identityType: number): Array<{
  key: 'personal' | 'org'
  label: string
  rows: ReturnType<typeof certRows>
}> {
  const rows = certRows(identityType)
  const sections: Array<{ key: 'personal' | 'org'; label: string; rows: ReturnType<typeof certRows> }> = []
  if (identityType !== 2) {
    const personal = rows.filter((r) => r.section === 'personal')
    if (personal.length > 0) sections.push({ key: 'personal', label: '个人认证', rows: personal })
  }
  const org = rows.filter((r) => r.section === 'org')
  if (org.length > 0) sections.push({ key: 'org', label: '组织认证', rows: org })
  return sections
}

export const CERT_LABELS: Record<number, string> = Object.fromEntries(
  CERT_DEFINITIONS.map((d) => [d.type, d.label]),
)
export const CERT_HINT: Record<number, string> = Object.fromEntries(
  CERT_DEFINITIONS.map((d) => [d.type, d.hint]),
)
export const EXTRA_FIELDS: Record<number, CertFieldDef[]> = Object.fromEntries(
  CERT_DEFINITIONS.map((d) => [d.type, d.fields]),
)

export const CERT_ERR_TEXT: Record<number, string> = {
  100002: '姓名与证件号不一致，请核对后重试',
  100007: '当前组织账号没有管理员权限，无法提交组织关系认证',
  100008: '请先完成实名认证',
  100009: '目标组织不存在、已停用或尚未完成入驻',
  100010: '认证审核中，请勿重复提交',
  100011: '请选择目标企业/组织',
  100012: '身份证照片与填写的姓名/证件号不一致，请核对后重新提交',
}

export function certErrorText(code: number): string {
  return CERT_ERR_TEXT[code] || ''
}
