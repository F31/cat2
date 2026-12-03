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
        // 按 cover 裁剪：取原图中心正方形再画到 120×120，避免非 1:1 头像被拉伸变形
        const side = Math.min(info.width || 120, info.height || 120) || 120
        const sx = ((info.width || side) - side) / 2
        const sy = ((info.height || side) - side) / 2
        ctx.drawImage(info.path, sx, sy, side, side, 40, 140, 120, 120)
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
