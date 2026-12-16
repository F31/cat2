import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'

export interface ShareCoverInfo {
  avatarURL: string
  name: string
  /** 状态标识（如「已实名」「已认证」「VIP」），与名片详情页保持一致 */
  badges?: string[]
  /** 身份信息：如「组织 · 职务」 */
  identity?: string
  /** 蓝字认证信息：个人认证（行业·身份）或组织关系（对方组织·关系） */
  certLine?: string
  /** 手机号（本人名片或已揭示时才有；当前名片分享不展示） */
  phone?: string
}

// useShareCover 生成 5:4 分享封面：头像 + 姓名 / 状态标识 / 组织与职务 / 认证信息。
// 分享封面与名片详情页使用同一套字段口径；展示开关关闭时由调用方传入空内容。
export function useShareCover(canvasId: string, info: ShareCoverInfo): string {
  const [cover, setCover] = useState('')
  const { avatarURL, name, identity = '', certLine = '', phone = '', badges = [] } = info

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

        // 状态标识（已实名/已认证/VIP）
        let y = 196
        const badgeLine = badges.slice(0, 3).join(' · ')
        if (badgeLine) {
          ctx.setFillStyle('#C2410C')
          ctx.setFontSize(20)
          ctx.fillText(badgeLine.slice(0, 20), 180, y)
          y += 32
        }

        const maxW = 296
        const drawWrapped = (text: string, color: string, size: number, maxLines: number, startY: number) => {
          ctx.setFillStyle(color)
          ctx.setFontSize(size)
          const chars = Array.from(text)
          const lines: string[] = []
          let cur = ''
          for (const ch of chars) {
            const next = cur + ch
            let w = 0
            try {
              w = ctx.measureText(next).width
            } catch {
              w = next.length * size
            }
            if (w > maxW && cur) {
              lines.push(cur)
              cur = ch
            } else {
              cur = next
            }
          }
          if (cur) lines.push(cur)
          const shown = lines.slice(0, maxLines)
          if (lines.length > maxLines) {
            shown[maxLines - 1] = `${shown[maxLines - 1].slice(0, Math.max(0, shown[maxLines - 1].length - 1))}…`
          }
          let lineY = startY
          shown.forEach((line) => {
            ctx.fillText(line, 180, lineY)
            lineY += size + 8
          })
          return lineY
        }

        // 组织与职务（个人为主；组织名片此段通常为空）
        if (identity) {
          y = drawWrapped(identity, '#3A362F', 22, 2, y)
          y += 4
        }

        // 蓝字认证信息（个人认证 / 组织关系）
        if (certLine) {
          y = drawWrapped(certLine, '#1D4ED8', 20, 2, y)
          y += 4
        }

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
        ctx.fillText('猫平方 · 找对人，办成事', 180, Math.min(Math.max(y + 10, 300), 372))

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
  }, [avatarURL, canvasId, name, identity, certLine, phone, badges])

  return cover
}
