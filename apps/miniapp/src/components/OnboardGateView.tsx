import Taro from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import StateView from './StateView'
import type { OnboardGateState } from '../hooks/useOnboardGate'

// 未入驻拦截占位：只出现提示与去入驻入口，不渲染任何业务操作。
export default function OnboardGateView({ state, onRetry }: { state: OnboardGateState; onRetry: () => void }) {
  if (state === 'error') {
    return (
      <StateView error errorText="入驻状态加载失败" onRetry={onRetry}>
        <View />
      </StateView>
    )
  }
  if (state === 'need') {
    return (
      <View className="detail-block">
        <Text className="detail-block__title">请先完成入驻</Text>
        <Text className="detail-block__body">完成入驻后即可浏览完整内容、使用消息与圈子。</Text>
        <Text className="detail-block__body">入驻需选择个人或企业/机构并填写资料，平台审核通过后生效。</Text>
        <Button className="btn-primary" onClick={() => void Taro.navigateTo({ url: '/pages/onboarding/index' })}>
          去入驻
        </Button>
        <Button className="btn-secondary" onClick={() => void Taro.switchTab({ url: '/pages/discover/index' })}>
          先逛逛广场
        </Button>
      </View>
    )
  }
  return (
    <StateView loading>
      <View />
    </StateView>
  )
}
