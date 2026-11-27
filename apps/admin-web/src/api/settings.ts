import { call } from './http'

export interface SettingItem {
  key: string
  type: string
  value: string
  default?: string
  description?: string
  sensitive?: boolean
}

export interface FeatureFlag {
  key: string
  enabled: boolean
  ratio?: number
  users?: number[]
}

export const settingsApi = {
  settings() {
    return call<{ items: SettingItem[] }>('GET', '/admin/v1/settings')
  },
  setSetting(key: string, value: string) {
    return call<{ saved: boolean }>('PUT', `/admin/v1/settings/${key}`, { value })
  },
  featureFlags() {
    return call<{ items: FeatureFlag[]; known?: Array<{ key: string; label: string; description?: string }> }>(
      'GET',
      '/admin/v1/feature-flags',
    )
  },
  setFeatureFlag(key: string, enabled: boolean, ratio = 0, users: string[] = []) {
    return call<{ saved: boolean }>('PUT', `/admin/v1/feature-flags/${key}`, { enabled, ratio, users })
  },
}
