import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'

// useShareCover 生成 5:4 分享封面：头像控制在 120px，避免微信分享卡片头像过大。
export function useShareCover(canvasId: string, avatarURL: string, name: string): string {
  const [cover, setCover] = useState('')

  useEffect(() => {
    let alive = true
    if (!avatarURL) {
      setCover('')
      return
    }
    const build = async () => {
      try {
        const info = await Taro.getImageInfo({ src: avatarURL })
        const ctx = Taro.createCanvasContext(canvasId)
        ctx.setFillStyle('#F8F7F4')
        ctx.fillRect(0, 0, 500, 400)
        ctx.setFillStyle('#211F1C')
        ctx.setFontSize(30)
        ctx.fillText((name || '猫平方名片').slice(0, 12), 180, 170)
        ctx.setFillStyle('#8A857C')
        ctx.setFontSize(20)
        ctx.fillText('猫平方 · 找对人，办成事', 180, 220)
        ctx.save()
        ctx.beginPath()
        ctx.arc(100, 200, 60, 0, Math.PI * 2)
        ctx.clip()
        // cover 方式绘制：按比例放大到覆盖 120×120，再居中偏移（圆形 clip 会裁掉多余部分）。
        // 只用 5 参数 drawImage —— 旧版 CanvasContext 不支持 9 参数形式，9 参数会被忽略。
        const tw = 120
        const th = 120
        const dx = 40
        const dy = 140
        const iw = info.width || tw
        const ih = info.height || th
        const scale = Math.max(tw / iw, th / ih)
        const dw = iw * scale
        const dh = ih * scale
        ctx.drawImage(info.path, dx - (dw - tw) / 2, dy - (dh - th) / 2, dw, dh)
        ctx.restore()
        ctx.draw(false, () => {
          setTimeout(() => {
            void Taro.canvasToTempFilePath({ canvasId, width: 500, height: 400, destWidth: 500, destHeight: 400 })
              .then((r) => {
                if (alive) setCover(r.tempFilePath)
              })
              .catch(() => undefined)
          }, 80)
        })
      } catch {
        if (alive) setCover('')
      }
    }
    void build()
    return () => {
      alive = false
    }
  }, [avatarURL, canvasId, name])

  return cover
}
