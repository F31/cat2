import type { Cert } from '@catcube/api-client'
import { certErrorText } from '../../services/certRegistry'

export function errText(e: unknown, fallback: string): string {
  const code = e && typeof e === 'object' && 'code' in e ? Number((e as { code: unknown }).code) : 0
  const mapped = certErrorText(code)
  if (mapped) return mapped
  const msg = e instanceof Error ? e.message : ''
  // 后端业务原因已带中文说明，去掉模块前缀后直接展示，避免只显示“提交失败”。
  if (msg) {
    const cleaned = msg.replace(/^(verify|profile|identity|circle|content|cube|trade|membership):\s*/i, '').trim()
    if (cleaned) return cleaned
  }
  return fallback
}

export function normalizeOrgID(v: string): string {
  return v
    .replace(/[\s\u3000]/g, '')
    .replace(/[０-９]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0))
}

export function isOrgID(v: string): boolean {
  return /^\d{1,19}$/.test(normalizeOrgID(v))
}

export function latestCertOf(certs: Cert[], type: number): Cert | null {
  let latest: Cert | null = null
  for (const c of certs) {
    if (c.cert_type !== type) continue
    if (!latest) {
      latest = c
      continue
    }
    const ct = new Date(c.submitted_at).getTime()
    const lt = new Date(latest.submitted_at).getTime()
    if (ct > lt) {
      latest = c
      continue
    }
    if (ct === lt) {
      const cl = String(c.id)
      const ll = String(latest.id)
      if (cl.length > ll.length || (cl.length === ll.length && cl > ll)) latest = c
    }
  }
  return latest
}

export function orgTypeLabel(raw?: string): string {
  const s = (raw || '').trim()
  if (!s) return '组织'
  if (s === 'company') return '企业'
  if (s === 'association') return '商协会'
  if (s === 'research') return '科研机构'
  if (s === 'service_org' || s === 'gov_service') return '服务机构'
  if (s === 'institution') return '机构'
  if (s === 'other') return '其他'
  if (s.includes('企业')) return '企业'
  if (s.includes('商协会')) return '商协会'
  if (s.includes('校友')) return '校友会'
  if (s.includes('高校')) return '高校'
  if (s.includes('科研')) return '科研机构'
  if (s.includes('服务')) return '服务机构'
  return s
}