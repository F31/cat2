import Taro from '@tarojs/taro'

export const AUTH_BACK_KEY = 'catcube.auth.from_protected'

export function markAuthBack(): void {
  try {
    Taro.setStorageSync(AUTH_BACK_KEY, '1')
  } catch {
    /* 存储失败时保持原返回行为 */
  }
}

// consumeAuthBack 受保护 Tab 从登录页返回时消费标记，避免再次弹登录。
export function consumeAuthBack(): boolean {
  try {
    const v = Taro.getStorageSync(AUTH_BACK_KEY)
    if (v !== '1') return false
    Taro.removeStorageSync(AUTH_BACK_KEY)
    return true
  } catch {
    return false
  }
}
