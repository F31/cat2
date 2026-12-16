import type { Cert } from '@catcube/api-client'

// 认证类型 → 展示用标识文案（仅在 status=1 已通过时使用）
const LABELS: Record<number, string> = {
  1: '已实名',
  2: '个人认证',
  3: '个人组织认证',
  4: '企业认证',
  5: '机构认证',
  6: '组织关系认证',
}

// certLabels 把已通过的认证转成标识文案（去重、按类型排序）。
// 用于名片分享封面：优先用「已实名/企业认证」表达身份，比自我介绍更可信。
// 名片/广场简化展示：个人认证只显示「行业·身份」，不显示字段名和简介。
export function simplifyPersonalCertMark(mark: string): string {
  const body = mark.replace(/^个人认证[：:]\s*/, '')
  const values: Record<string, string> = {}
  for (const token of body.split(/\s*·\s*/)) {
    const m = token.match(/^(身份|行业|简介)[：:]\s*(.*)$/)
    if (m) values[m[1]] = m[2].trim()
  }
  const industry = values['行业'] || ''
  const identity = values['身份'] || ''
  if (industry || identity) return [industry, identity].filter(Boolean).join('·')
  return body.replace(/^(身份|行业|简介)[：:]\s*/g, '').split(/\s*·\s*/).filter(Boolean).join('·')
}

// 组织关系认证：显示「对方组织·关系」，如 人工智能发展协会·单位理事。
export function simplifyOrgRelationMark(mark: string, selfName?: string): string {
  const body = mark.replace(/^组织关系认证[：:]\s*/, '')
  const values: Record<string, string> = {}
  for (const token of body.split(/\s*·\s*/)) {
    const m = token.match(/^(主体组织|关联组织|关系|有效期)[：:]\s*(.*)$/)
    if (m) values[m[1]] = m[2].trim()
  }
  const anchor = values['主体组织'] || ''
  const target = values['关联组织'] || ''
  const relation = values['关系'] || ''
  const self = (selfName || '').trim()
  let other = ''
  if (anchor && target) {
    if (self && (self === anchor || self.includes(anchor) || anchor.includes(self))) other = target
    else if (self && (self === target || self.includes(target) || target.includes(self))) other = anchor
    else other = target
  } else {
    other = target || anchor
  }
  if (other && relation) return `${other}·${relation}`
  if (other) return other
  if (relation) return relation
  return body.split(/\s*·\s*/).filter(Boolean).join('·')
}

export function certLabels(certs: Cert[]): string[] {
  const seen: string[] = []
  for (const t of [1, 2, 3, 4, 5, 6]) {
    const hit = certs.find((c) => c.cert_type === t && c.status === 1)
    const label = hit ? LABELS[t] : ''
    if (label && !seen.includes(label)) seen.push(label)
  }
  return seen
}
