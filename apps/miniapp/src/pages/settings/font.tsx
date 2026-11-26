import { useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import { FONT_SCALE_LABEL, getFontScale, setFontScale, type FontScale } from '../../services/font'

const OPTIONS: Array<{ value: FontScale; desc: string; sample: string }> = [
  { value: 'small', desc: '标准字号，一屏看更多', sample: '28px' },
  { value: 'medium', desc: '比标准大 15%，推荐', sample: '32px' },
  { value: 'large', desc: '比标准大 30%，适合长辈', sample: '36px' },
]

// 字号设置：小/标准/大，实时预览；保存后全局生效。
export default function FontSettings() {
  const [scale, setScale] = useState<FontScale>(getFontScale())

  const save = () => {
    setFontScale(scale)
    Taro.showToast({ title: '已保存并应用', icon: 'success', duration: 900 })
    setTimeout(() => {
      void Taro.reLaunch({ url: '/pages/discover/index' })
    }, 700)
  }

  const factor = scale === 'medium' ? 1.15 : scale === 'large' ? 1.3 : 1
  const fs = (n: number) => `${(n * factor).toFixed(1)}rpx`

  return (
    <View className={`page fs-${scale}`}>
      <View className="font-preview">
        <Text className="font-preview__title" style={{ fontSize: fs(22) }}>
          字号预览
        </Text>
        <Text className="font-preview__heading" style={{ fontSize: fs(36) }}>
          猫平方 · 连接合作机会
        </Text>
        <Text className="font-preview__body" style={{ fontSize: fs(26) }}>
          这是一段示例文字。调整字号后，发现、圈子、猫立方、名片等页面的正文与标题会一起变化。
        </Text>
        <View className="font-preview__meta">
          <Text style={{ fontSize: fs(22) }}>示例标签 · 2026-11-13</Text>
        </View>
        <Button className="btn-primary font-preview__btn" style={{ fontSize: fs(28) }}>
          示例按钮
        </Button>
      </View>

      <Text className="font-options__title">选择字号</Text>
      <View className="font-options">
        {OPTIONS.map((o) => (
          <View
            key={o.value}
            className={`font-option ${scale === o.value ? 'font-option--active' : ''}`}
            onClick={() => setScale(o.value)}
          >
            <View className="font-option__left">
              <Text className={`font-option__name fs-${o.value}`}>{FONT_SCALE_LABEL[o.value]}</Text>
              <Text className="font-option__desc">{o.desc}</Text>
            </View>
            <View className={`font-option__check ${scale === o.value ? 'font-option__check--on' : ''}`}>
              {scale === o.value ? <Text>✓</Text> : null}
            </View>
          </View>
        ))}
      </View>

      <Text className="font-hint">保存后立即应用到全部页面；底部导航栏字号由微信控制，不受影响。</Text>

      <Button className="btn-primary" style={{ marginTop: '32px' }} onClick={save}>
        保存并应用
      </Button>
    </View>
  )
}
