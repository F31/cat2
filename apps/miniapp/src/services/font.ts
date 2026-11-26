import Taro from '@tarojs/taro'

export type FontScale = 'small' | 'medium' | 'large'

export const FONT_SCALE_KEY = 'font_scale'

export const FONT_SCALE_LABEL: Record<FontScale, string> = {
  small: '小',
  medium: '标准',
  large: '大',
}

// 字号偏好存本地：所有页面根节点读取后挂 fs-* 类。
// 加缓存与异常兜底，避免个别机型存储异常导致页面渲染抛错（白屏）。
let cached: FontScale | null = null

export function getFontScale(): FontScale {
  if (cached) return cached
  let value: FontScale = 'medium'
  try {
    const v = Taro.getStorageSync(FONT_SCALE_KEY)
    if (v === 'small' || v === 'large') value = v
  } catch {
    value = 'medium'
  }
  cached = value
  return value
}

export function setFontScale(v: FontScale): void {
  cached = v
  try {
    Taro.setStorageSync(FONT_SCALE_KEY, v)
  } catch {
    /* 存储失败不影响本次会话 */
  }
}

export function fontClass(): string {
  return `fs-${getFontScale()}`
}
