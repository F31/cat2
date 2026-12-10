// 小程序版本与修订历史（发布时更新；「关于」页读取这里）
export interface ChangelogItem {
  version: string
  date: string
  notes: string[]
}

export const APP_VERSION = '0.1.69'
export const RELEASED_AT = '2026-12-10 18:10'

// 保留最近 5 个版本
export const CHANGELOG: ChangelogItem[] = [
  {
    version: '0.1.69',
    date: '2026-12-10',
    notes: ['新增「关于」页：当前版本、发布时间与修订历史'],
  },
  {
    version: '0.1.68',
    date: '2026-12-10',
    notes: ['我的名片预览完整展示已填资料（行业/需求/供给/优势/背景/组织能力）'],
  },
  {
    version: '0.1.67',
    date: '2026-12-10',
    notes: ['名片预览的认证标识按类型去重，修复重复「已实名」'],
  },
  {
    version: '0.1.66',
    date: '2026-12-10',
    notes: [
      '身份核验改为先二选一（个人 / 企业机构）再填资料',
      '新增「我的名片」预览页，编辑入口独立',
      '内容详情/消息/圈子/猫立方/发布增加身份核验浮窗引导',
    ],
  },
  {
    version: '0.1.65',
    date: '2026-12-07',
    notes: ['认证页补入驻核验与组织关系认证入口'],
  },
]
