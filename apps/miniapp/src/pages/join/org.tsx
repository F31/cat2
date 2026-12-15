import { useEffect } from 'react'
import Taro from '@tarojs/taro'
import { View } from '@tarojs/components'

// 旧版入驻页已废弃：直接进入新的入驻身份选择流程，避免绕过入驻审核只更新名片。
export default function LegacyJoinRedirect() {
  useEffect(() => {
    void Taro.redirectTo({ url: '/pages/onboarding/index' })
  }, [])
  return <View />
}
