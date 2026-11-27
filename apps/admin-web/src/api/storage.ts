import { call } from './http'

export interface StorageStatus {
  provider: string
  bucket?: string
  region?: string
  root?: string
  connected: boolean
  configured: boolean
  message?: string
  latency_ms?: number
  checked_at?: string
  public_base_url?: string
}

export interface StorageUsage {
  platform_bytes: number
  platform_files: number
  active_bytes: number
  active_files: number
  local_bytes?: number
  local_files?: number
}

export const storageApi = {
  status() {
    return call<StorageStatus>('GET', '/admin/v1/storage/status')
  },
  usage() {
    return call<StorageUsage>('GET', '/admin/v1/storage/usage')
  },
  test() {
    return call<StorageStatus>('POST', '/admin/v1/storage/test')
  },
}
