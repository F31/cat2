import { useState } from 'react'
import { View, Text } from '@tarojs/components'
import type { Completion } from '@catcube/api-client'

export interface ProfilePromptBarProps {
  completion?: Completion | null
  onTap?: () => void
}

// 本次运行内是否已关闭；重新进入小程序后再次提示。
let dismissedThisSession = false

// 完善资料提示条：第二层五项缺一即显示，填全自动消失；可本次关闭。
export default function ProfilePromptBar({ completion, onTap }: ProfilePromptBarProps) {
  const [, setTick] = useState(0)
  if (!completion || completion.complete || dismissedThisSession) return null
  return (
    <View className="profile-prompt" onClick={onTap}>
      <Text className="profile-prompt__text">完善资料，获得更精准的匹配</Text>
      <Text className="profile-prompt__action">去完善</Text>
      <Text
        className="profile-prompt__close"
        onClick={(e) => {
          e.stopPropagation()
          dismissedThisSession = true
          setTick((v) => v + 1)
        }}
      >
        ×
      </Text>
    </View>
  )
}
