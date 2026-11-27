export function fmtTime(v: unknown): string {
  if (typeof v !== 'string' || !v) return ''
  return v.slice(0, 16).replace('T', ' ')
}

export function timedInfo(fields: Record<string, unknown>): string {
  const start = fmtTime(fields.start_at)
  const end = fmtTime(fields.end_at)
  const time = start && end ? `${start} 至 ${end}` : start || end || '待定'
  const lines = [`时间：${time}`]
  if (fields.location) lines.push(`地点：${String(fields.location)}`)
  if (fields.venue_point) lines.push(`场地：${String(fields.venue_point)}`)
  if (fields.signup_method) lines.push(`报名方式：${String(fields.signup_method)}`)
  if (fields.intro) lines.push(`简介：${String(fields.intro)}`)
  return lines.join('\n')
}

export function isPast(v: unknown): boolean {
  if (typeof v !== 'string' || !v) return false
  const t = Date.parse(v)
  return Number.isFinite(t) && t < Date.now()
}
