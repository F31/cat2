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
export function certLabels(certs: Cert[]): string[] {
  const seen: string[] = []
  for (const t of [1, 2, 3, 4, 5, 6]) {
    const hit = certs.find((c) => c.cert_type === t && c.status === 1)
    const label = hit ? LABELS[t] : ''
    if (label && !seen.includes(label)) seen.push(label)
  }
  return seen
}
