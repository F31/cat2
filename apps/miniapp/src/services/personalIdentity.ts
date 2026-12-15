import type { Cert, PersonalIdentity } from '@catcube/api-client'

/**
 * 个人身份信息统一来源：
 * - 个人认证（type 2）→ extra.identity_label
 * - 个人组织认证（type 3）→ target_org_name + extra.position
 * 名片编辑页不再手填公司/职务/协会/身份标签。
 */
export function personalIdentityOfCerts(certs: Cert[]): PersonalIdentity {
  const info: PersonalIdentity = {}
  for (const c of certs) {
    if (c.status !== 1) continue
    if (c.cert_type === 2) {
      const label = (c.extra?.identity_label ?? '').trim()
      if (label) info.identity_label = label
    } else if (c.cert_type === 3) {
      const position = (c.extra?.position ?? '').trim()
      if (position) info.position = position
      const org = (c.target_org_name ?? '').trim()
      if (org) info.org_name = org
    }
  }
  return info
}

export function personalIdentityLines(info?: PersonalIdentity): string[] {
  if (!info) return []
  const lines: string[] = []
  if (info.identity_label) lines.push(`个人身份：${info.identity_label}`)
  const orgLine = [info.org_name, info.position].filter(Boolean).join(' · ')
  if (orgLine) lines.push(orgLine)
  return lines
}

export function personalIdentityText(info?: PersonalIdentity): string {
  return personalIdentityLines(info).join(' · ')
}
