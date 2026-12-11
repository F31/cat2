import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text } from '@tarojs/components'
import { BUNDLED_RELEASE, loadReleaseInfo, type ReleaseInfo } from '../../services/appInfo'

// 关于：当前版本、发布时间、最近 5 个版本的修订历史（读取 release.json，动态更新）。
export default function About() {
  const [runtime, setRuntime] = useState('')
  const [info, setInfo] = useState<ReleaseInfo>(BUNDLED_RELEASE)

  useDidShow(() => {
    try {
      const v = Taro.getAccountInfoSync?.()?.miniProgram?.version
      if (v) setRuntime(v)
    } catch {
      /* 开发环境可能取不到 */
    }
  })

  useEffect(() => {
    void loadReleaseInfo().then(setInfo)
  }, [])

  return (
    <View className={`page ${fontClass()}`}>
      <View className="detail-block">
        <Text className="detail-block__title">猫平方</Text>
        <Text className="detail-block__body">当前版本：{runtime || info.version}</Text>
        <Text className="detail-block__body">发布时间：{info.released_at}</Text>
        {runtime && runtime !== info.version ? (
          <Text className="form-field__hint">内置版本号：{info.version}</Text>
        ) : null}
      </View>

      <View className="detail-block">
        <Text className="detail-block__title">修订历史</Text>
        {info.changelog.slice(0, 5).map((c) => (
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
