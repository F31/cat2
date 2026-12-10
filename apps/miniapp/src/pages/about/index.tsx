import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text } from '@tarojs/components'
import { APP_VERSION, CHANGELOG, RELEASED_AT } from '../../services/appInfo'

// 关于：当前版本、发布时间、最近 5 个版本的修订历史。
export default function About() {
  const [runtime, setRuntime] = useState('')

  useDidShow(() => {
    try {
      const info = Taro.getAccountInfoSync?.()
      const v = info?.miniProgram?.version
      if (v) setRuntime(v)
    } catch {
      /* 开发环境可能取不到 */
    }
  })

  return (
    <View className={`page ${fontClass()}`}>
      <View className="detail-block">
        <Text className="detail-block__title">猫平方</Text>
        <Text className="detail-block__body">当前版本：{runtime || APP_VERSION}</Text>
        <Text className="detail-block__body">发布时间：{RELEASED_AT}</Text>
        {runtime && runtime !== APP_VERSION ? (
          <Text className="form-field__hint">内置版本号：{APP_VERSION}</Text>
        ) : null}
      </View>

      <View className="detail-block">
        <Text className="detail-block__title">修订历史</Text>
        {CHANGELOG.slice(0, 5).map((c) => (
          <View key={c.version} className="detail-block" style={{ marginTop: '12px' }}>
            <Text className="detail-block__body">
              v{c.version} · {c.date}
            </Text>
            {c.notes.map((n) => (
              <Text key={n} className="detail-block__body">
                · {n}
              </Text>
            ))}
          </View>
        ))}
      </View>
    </View>
  )
}
