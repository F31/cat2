import { call } from './http'

export interface AuditEntry {
  id: number
  actor_id: string
  actor_name?: string
  actor_type: number
  channel?: string
  action: string
  action_label?: string
  target_ref?: string
  detail?: Record<string, unknown>
  result: number
  ip?: string
  request_id?: string
  hash?: string
  prev_hash?: string
  created_at?: number
  archived?: boolean
}

export interface DeadLetter {
  event_id: string
  topic: string
  space_id: number
  occurred_at: string
}

export const opsApi = {
  broadcastNotice(userIds: string[], title: string, content: string, reason: string) {
    return call<{ sent: number }>('POST', '/admin/v1/notices/broadcast', {
      user_ids: userIds,
      title,
      content,
      reason,
    })
  },
  overdueAffiliations(days = 7) {
    return call<{ items: Array<{ id: string; user_id: string; org_id: string; role?: string }> }>(
      'GET',
      `/admin/v1/affiliations/overdue?days=${days}`,
    )
  },
  resolveAffiliation(id: string, pass: boolean, reason: string) {
    return call<{ resolved: boolean }>('POST', `/admin/v1/affiliations/${id}/resolve`, { pass, reason })
  },
  adminDissolveCircle(id: string, reason: string) {
    return call<{ dissolved: boolean }>('POST', `/admin/v1/circles/${id}/dissolve`, { reason })
  },
  badgeDefs() {
    return call<{ items: Array<{ code: string; label: string; level: number }> }>('GET', '/admin/v1/badges')
  },
  upsertBadge(code: string, label: string, level: number) {
    return call<{ saved: boolean }>('PUT', `/admin/v1/badges/${code}`, { label, level })
  },
  grantBadge(subjectType: string, subjectId: string, code: string, grant: boolean) {
    return call<{ ok: boolean }>('POST', '/admin/v1/badges/grant', {
      subject_type: subjectType,
      subject_id: subjectId,
      code,
      grant,
    })
  },
  audits(
    f: { actor_id?: string; action?: string; result?: string; target_ref?: string; limit?: number },
    signal?: AbortSignal,
  ) {
    const qs = new URLSearchParams()
    Object.entries(f).forEach(([k, v]) => {
      if (v !== undefined && v !== null && v !== '') qs.set(k, String(v))
    })
    return call<{ items: AuditEntry[] }>('GET', `/admin/v1/audits?${qs.toString()}`, undefined, undefined, signal)
  },
  auditDetail(id: number) {
    return call<AuditEntry>('GET', `/admin/v1/audits/${id}`)
  },
  testSMS(phone: string) {
    return call<{ sent: boolean; provider_id?: string; template_id?: string; note?: string }>(
      'POST',
      '/admin/v1/sms/test',
      { phone },
    )
  },
  deadLetters() {
    return call<{ items: DeadLetter[] }>('GET', '/admin/v1/dead-letters')
  },
  replayDeadLetter(eventId: string) {
    return call<{ replayed: boolean }>('POST', `/admin/v1/dead-letters/${eventId}/replay`)
  },
}
