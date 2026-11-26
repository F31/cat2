import Taro from '@tarojs/taro'
import type { ReactNode } from 'react'
import { View, Text } from '@tarojs/components'

export interface NavAction {
  label: string
  onClick: () => void
}

interface NavBarProps {
  title: string
  actions?: NavAction[]
  background?: string
  children?: ReactNode
}

// 自定义导航栏：避让微信胶囊，跟随暖灰底设计系统。
export default function NavBar({ title, actions, background }: NavBarProps) {
  let statusBarHeight = 20
  let navHeight = 44
  let capsuleLeft = 300
  let windowWidth = 375
  try {
    const info = Taro.getSystemInfoSync()
    statusBarHeight = info.statusBarHeight ?? 20
    windowWidth = info.windowWidth ?? 375
    const rect = Taro.getMenuButtonBoundingClientRect?.()
    if (rect && rect.height > 0) {
      navHeight = rect.height + Math.max(0, rect.top - statusBarHeight) * 2
      capsuleLeft = rect.left
    }
  } catch {
    /* 开发工具兜底 */
  }
  const total = statusBarHeight + navHeight
  const rightPad = Math.max(12, windowWidth - capsuleLeft + 8)

  return (
    <>
      <View style={{ height: `${total}px`, flex: '0 0 auto' }} />
      <View className="app-navbar" style={{ paddingTop: `${statusBarHeight}px`, height: `${total}px`, background }}>
        <View className="app-navbar__inner" style={{ height: `${navHeight}px`, paddingRight: `${rightPad}px` }}>
          <Text className="app-navbar__title">{title}</Text>
          {actions && actions.length > 0 ? (
            <View className="app-navbar__actions">
              {actions.map((a) => (
                <Text key={a.label} className="app-navbar__action" onClick={a.onClick}>
                  {a.label}
                </Text>
              ))}
            </View>
          ) : null}
        </View>
      </View>
    </>
  )
}
