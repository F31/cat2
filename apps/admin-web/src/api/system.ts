import { call } from './http'

export const systemApi = {
  exports(all = false) {
    return call<{ items: Array<{ id: string; template: string; status: number; rows: number; error?: string }> }>(
      'GET',
      `/admin/v1/exports?all=${all ? 1 : 0}`,
    )
  },
  createExport(template: string, from: number, to: number) {
    return call<{ id: string; status: number }>('POST', '/admin/v1/exports', { template, from, to })
  },
  downloadExport(id: string) {
    return call<{ url: string }>('GET', `/admin/v1/exports/${id}/download`)
  },
  discoveryMetrics() {
    return call<{
      window_hours: number
      impressions: number
      unique_users: number
      unique_refs: number
      clicks: number
      ctr: number
      top_refs: Array<{ ref: string; count: number }>
      buckets?: Array<{ bucket: number; impressions: number; users: number; clicks: number; ctr: number }>
    }>('GET', '/admin/v1/discovery/metrics')
  },
  dashboard() {
    return call<{ metrics: Record<string, number>; sections: Record<string, Record<string, number>> }>(
      'GET',
      '/admin/v1/dashboard',
    )
  },
  dashboardFunnel(days = 7) {
    return call<{
      days: number
      steps: Array<{ key: string; label: string; users: number; conversion: number }>
    }>('GET', `/admin/v1/dashboard/funnel?days=${days}`)
  },
  jobs() {
    return call<{ items: string[] }>('GET', '/admin/v1/jobs')
  },
  runJob(name: string) {
    return call<{ ran: boolean; job: string }>('POST', `/admin/v1/jobs/${name}/run`)
  },
}
