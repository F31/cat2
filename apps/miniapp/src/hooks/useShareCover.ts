import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'

export interface ShareCoverInfo {
  avatarURL: string
  name: string
  /** 认证标识（如「已实名」「企业认证」），优先于自我介绍展示 */
  badges?: string[]
  /** 身份信息：如「个人 · 智能制造 · 找投资人」 */
  identity?: string
  /** 手机号（本人名片或已揭示时才有） */
  phone?: string
}

// useShareCover 生成 5:4 分享封面：头像 120px（圆形裁切），右侧三行：姓名 / 身份 / 手机号。
// 分享卡片上要能一眼看出"是谁、什么身份、怎么联系"，所以手机号与身份信息放在封面里。
export function useShareCover(canvasId: string, info: ShareCoverInfo): string {
  const [cover, setCover] = useState('')
  const { avatarURL, name, identity = '', phone = '', badges = [] } = info

  useEffect(() => {
    let alive = true
    if (!avatarURL) {
      setCover('')
      return
    }
    const build = async () => {
      try {
        const src = await Taro.getImageInfo({ src: avatarURL })
        const ctx = Taro.createCanvasContext(canvasId)
        ctx.setFillStyle('#F8F7F4')
        ctx.fillRect(0, 0, 500, 400)

        // 姓名
        ctx.setFillStyle('#211F1C')
        ctx.setFontSize(30)
        ctx.fillText((name || '猫平方名片').slice(0, 12), 180, 160)

        // 认证标识（已实名/企业认证…）优先于自我介绍，画在姓名下方第一行
        let y = 196
        const badgeLine = badges.slice(0, 3).join(' · ')
        if (badgeLine) {
          ctx.setFillStyle('#C2410C')
          ctx.setFontSize(20)
          ctx.fillText(badgeLine.slice(0, 20), 180, y)
          y += 32
        }

        // 身份信息：超宽自动换行（右侧可用宽度 = 500 - 180 - 24）
        const idLine = identity || '猫平方用户'
        ctx.setFillStyle('#3A362F')
        ctx.setFontSize(22)
        const maxW = 296
        const chars = Array.from(idLine)
        const lines: string[] = []
        let cur = ''
        for (const ch of chars) {
          const next = cur + ch
          let w = 0
          try {
            w = ctx.measureText(next).width
          } catch {
            w = next.length * 22 // 兜底：按字号估算
          }
          if (w > maxW && cur) {
            lines.push(cur)
            cur = ch
          } else {
            cur = next
          }
        }
        if (cur) lines.push(cur)
        // 最多两行，超出用省略号，避免挤掉手机号
        const shown = lines.slice(0, 2)
        if (lines.length > 2) shown[1] = `${shown[1].slice(0, Math.max(0, shown[1].length - 1))}…`
        shown.forEach((line) => {
          ctx.fillText(line, 180, y)
          y += 30
        })
        y += 4

        // 手机号（有才画）
        if (phone) {
          ctx.setFillStyle('#2F54EB')
          ctx.setFontSize(24)
          ctx.fillText(phone, 180, y)
          y += 34
        }

        // 品牌落款
        ctx.setFillStyle('#8A857C')
        ctx.setFontSize(18)
        ctx.fillText('猫平方 · 找对人，办成事', 180, Math.max(y + 10, 300))

        // 头像：圆形裁切 + cover 绘制
        ctx.save()
        ctx.beginPath()
        ctx.arc(100, 190, 60, 0, Math.PI * 2)
        ctx.clip()
        // 只用 5 参数 drawImage —— 旧版 CanvasContext 不支持 9 参数形式，9 参数会被忽略。
        const tw = 120
        const th = 120
        const dx = 40
        const dy = 130
        const iw = src.width || tw
        const ih = src.height || th
        const scale = Math.max(tw / iw, th / ih)
        const dw = iw * scale
        const dh = ih * scale
        ctx.drawImage(src.path, dx - (dw - tw) / 2, dy - (dh - th) / 2, dw, dh)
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
  }, [avatarURL, canvasId, name, identity, phone, badges])

  return cover
}
