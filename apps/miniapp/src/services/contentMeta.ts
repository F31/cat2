// 内容类型元数据注册表：发布表单、详情页、我的发布共用同一份字段与分区定义。
// 后端通过 /content-kinds 提供 required 等约束；前端展示元数据集中在这里，避免多页重复。

export interface FieldDef {
  key: string
  label: string
  required?: boolean
  multiline?: boolean
  number?: boolean
  datetime?: boolean
  options?: string[]
  imageMax?: number
  imageInt?: boolean
}

export const KINDS: { key: string; label: string }[] = [
  { key: 'project', label: '项目' },
  { key: 'product', label: '产品' },
  { key: 'meeting', label: '会议' },
  { key: 'event', label: '活动' },
]

const PROJECT_TYPES = ['产业园区', '智能制造', '能源环保', '数字基建', '文旅文创', '其他']
const COOPERATION_MODES = ['联合投资', '联合体承接', '方案合作', '代理分销', '其他']
const PRODUCT_CATEGORIES = ['智能装备', '工业软件', '硬件终端', '耗材配件', '服务方案', '其他']
const EVENT_TYPES = ['行业峰会', '闭门对接', '展会展览', '培训沙龙', '其他']

// 字段对齐 PRD 8.5：项目 / 产品 / 会议 / 活动。
export const FIELDS: Record<string, FieldDef[]> = {
  project: [
    { key: 'project_type', label: '项目类型', required: true, options: PROJECT_TYPES },
    { key: 'cooperation_mode', label: '合作模式', required: true, options: COOPERATION_MODES },
    { key: 'budget_text', label: '预算说明（如"面议"）' },
    { key: 'amount_wan', label: '预算金额（万元）', number: true },
    { key: 'demander', label: '需求方' },
    { key: 'undertaker', label: '承接方' },
    { key: 'image_file_ids', label: '项目图片（最多5张）', required: true, imageMax: 5 },
    { key: 'core_strength', label: '项目核心优势', required: true, multiline: true },
    { key: 'cooperation_demand', label: '合作需求说明', multiline: true },
    { key: 'key_points', label: '项目关键点描述', required: true, multiline: true },
    { key: 'intro', label: '项目简介', multiline: true },
    { key: 'target_customers', label: '目标客户', required: true },
    { key: 'target_channels', label: '目标渠道', required: true },
    { key: 'contact_phone', label: '合作联系（手机号，会员可见）' },
  ],
  product: [
    { key: 'category', label: '产品分类', required: true, options: PRODUCT_CATEGORIES },
    { key: 'brand', label: '品牌' },
    { key: 'spec', label: '规格型号' },
    { key: 'unit_price_text', label: '单价' },
    { key: 'supply_cycle', label: '供货周期' },
    { key: 'carousel_file_ids', label: '产品图片轮播（最多8张）', required: true, imageMax: 8 },
    { key: 'core_strength', label: '产品核心优势', required: true, multiline: true },
    { key: 'application_scenario', label: '应用场景', multiline: true },
    { key: 'agency_policy', label: '代理政策', multiline: true },
    { key: 'key_points', label: '产品关键点描述', required: true, multiline: true },
    { key: 'target_customers', label: '目标客户', required: true },
    { key: 'target_channels', label: '目标渠道', required: true },
    { key: 'intro', label: '产品简介', multiline: true },
    { key: 'contact_phone', label: '合作联系（手机号，会员可见）' },
  ],
  meeting: [
    { key: 'theme', label: '会议主题', required: true },
    { key: 'host', label: '主办单位', required: true },
    { key: 'cover_file_id', label: '会议封面', imageMax: 1, imageInt: true },
    { key: 'start_at', label: '开始时间', required: true, datetime: true },
    { key: 'end_at', label: '结束时间', required: true, datetime: true },
    { key: 'location', label: '地点', required: true },
    { key: 'signup_method', label: '报名方式', required: true },
    { key: 'participant_limit', label: '人数上限', number: true },
    { key: 'attendee_target', label: '参会对象' },
    { key: 'agenda', label: '会议议程', multiline: true },
    { key: 'intro', label: '会议简介', multiline: true },
  ],
  event: [
    { key: 'event_type', label: '活动类型', required: true, options: EVENT_TYPES },
    { key: 'host', label: '主办方', required: true },
    { key: 'poster_file_id', label: '活动海报', required: true, imageMax: 1, imageInt: true },
    { key: 'start_at', label: '开始时间', required: true, datetime: true },
    { key: 'end_at', label: '结束时间', required: true, datetime: true },
    { key: 'location', label: '地点', required: true },
    { key: 'signup_method', label: '报名方式', required: true },
    { key: 'participant_limit', label: '人数上限', number: true },
    { key: 'ticketing_plan', label: '票务方案', multiline: true },
    { key: 'intro', label: '活动简介', multiline: true },
  ],
}

export const FIELD_LABELS: Record<string, string> = {
  amount_wan: '金额（万元）',
  stage: '阶段',
  core_strength: '核心优势',
  key_points: '关键点',
  intro: '简介',
  target_customers: '目标客户',
  target_channels: '目标渠道',
  carousel_file_ids: '产品图片',
  image_file_ids: '项目图片',
  venue_point: '场馆点位',
  participant_limit: '人数上限',
  participant_count: '已报名人数',
  signup_method: '报名方式',
  signup_required: '报名方式',
  start_at: '开始时间',
  end_at: '结束时间',
  location: '地点',
  project_type: '项目类型',
  cooperation_mode: '合作方式',
  budget_text: '预算',
  demander: '需求方',
  undertaker: '承接方',
  cooperation_demand: '合作需求',
  category: '产品分类',
  brand: '品牌',
  spec: '规格型号',
  unit_price_text: '单价',
  supply_cycle: '供货周期',
  application_scenario: '应用场景',
  agency_policy: '代理政策',
  theme: '会议主题',
  host: '主办方',
  attendee_target: '参会对象',
  agenda: '议程',
  event_type: '活动类型',
  ticketing_plan: '票务方案',
  contact_phone: '合作联系',
  cover_file_id: '封面',
  poster_file_id: '海报',
}

export const KIND_TITLE: Record<string, string> = Object.fromEntries(
  KINDS.flatMap((k) => [
    [k.key, `${k.label}详情`],
    [`content.${k.key}`, `${k.label}详情`],
  ]),
)
export const KIND_GLYPH: Record<string, string> = Object.fromEntries(
  KINDS.map((k) => [k.key, k.label.slice(0, 1)]),
)

export const KIND_SECTIONS: Record<string, Array<[string, string]>> = {
  project: [
    ['project_type', '项目类型'],
    ['cooperation_mode', '合作方式'],
    ['budget_text', '预算'],
    ['demander', '需求方'],
    ['undertaker', '承接方'],
    ['target_customers', '目标客户'],
    ['target_channels', '目标渠道'],
    ['cooperation_demand', '合作需求'],
    ['core_strength', '项目核心优势'],
    ['key_points', '项目关键点'],
    ['intro', '项目简介'],
    ['contact_phone', '合作联系'],
  ],
  product: [
    ['category', '产品分类'],
    ['brand', '品牌'],
    ['spec', '规格型号'],
    ['unit_price_text', '单价'],
    ['supply_cycle', '供货周期'],
    ['target_customers', '目标客户'],
    ['target_channels', '目标渠道'],
    ['core_strength', '产品核心优势'],
    ['key_points', '产品关键点'],
    ['application_scenario', '应用场景'],
    ['agency_policy', '代理政策'],
    ['intro', '产品简介'],
    ['contact_phone', '合作联系'],
  ],
  meeting: [
    ['theme', '会议主题'],
    ['host', '主办方'],
    ['attendee_target', '参会对象'],
    ['agenda', '会议议程'],
    ['signup_required', '报名方式'],
    ['intro', '会议简介'],
  ],
  event: [
    ['event_type', '活动类型'],
    ['host', '主办方'],
    ['attendee_target', '参会对象'],
    ['agenda', '活动议程'],
    ['ticketing_plan', '票务方案'],
    ['signup_required', '报名方式'],
    ['intro', '活动简介'],
  ],
}

// 六类详情页共用壳（详细设计 5.6）：基本信息/认证标识/标签/需求供给/核心优势/简介；
// 底部「关注Ta / 联系Ta（会员）」；游客可看，联系方式仅会员可见。
