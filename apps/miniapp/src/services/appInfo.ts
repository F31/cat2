import Taro from '@tarojs/taro'
import { BASE_URL } from './request'
import release from '../config/release.json'

// 版本与更新历史不在代码里写死：统一维护在 config/release.json，
// 运行时优先读取线上 release.json（改文件即可更新，无需发版），失败回退内置副本。
export interface ChangelogItem {
  version: string
  date: string
  notes: string[]
}

export interface ReleaseInfo {
  version: string
  released_at: string
  changelog: ChangelogItem[]
}

export const BUNDLED_RELEASE = release as ReleaseInfo

export const APP_VERSION = BUNDLED_RELEASE.version
export const RELEASED_AT = BUNDLED_RELEASE.released_at
export const CHANGELOG: ChangelogItem[] = BUNDLED_RELEASE.changelog

// 线上发布信息文件（部署时由 scripts/sync-release.mjs 同步到站点根目录）
// 由 API 基址推导，避免多域名环境下手写域名不一致
export const RELEASE_URL = `${BASE_URL.replace(/\/api\/mp\/v1$/, '')}/release.json`

function valid(d: unknown): d is ReleaseInfo {
  if (!d || typeof d !== 'object') return false
  const v = d as Partial<ReleaseInfo>
  return typeof v.version === 'string' && v.version !== '' && Array.isArray(v.changelog)
}

/** 动态读取发布信息；失败时回退到随包内置的 release.json。 */
export async function loadReleaseInfo(): Promise<ReleaseInfo> {
  try {
    const res = await Taro.request<ReleaseInfo>({
      url: `${RELEASE_URL}?t=${Date.now()}`,
      method: 'GET',
      timeout: 3000,
      dataType: 'json',
    })
    if (res.statusCode === 200 && valid(res.data)) return res.data
  } catch {
    /* 网络不可用/非 JSON：回退内置 */
  }
  return BUNDLED_RELEASE
}
