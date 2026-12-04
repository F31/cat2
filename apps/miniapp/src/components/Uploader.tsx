import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { Image, Text, View } from '@tarojs/components'
import { uploadMedia, api } from '../services/request'
import { mediaURL } from '../services/media'
import { ensureLogin } from '../services/auth'

export interface UploaderProps {
  label: string
  value: string[]
  max?: number
  required?: boolean
  /** 需要 1:1 方图（头像/Logo）：非方图会提示，避免分享卡片裁切异常 */
  square?: boolean
  onChange: (fileIds: string[]) => void
}

const DEFAULT_MAX_SIZE = 5 * 1024 * 1024

function contentTypeOf(path: string): string | null {
  const lower = path.toLowerCase()
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg'
  if (lower.endsWith('.png')) return 'image/png'
  return null
}

// confirmSquare 头像/Logo 的方图校验：非 1:1 时明确提示（分享卡片按方图裁切），
// 允许"继续使用"或"重新选择"。已是方图（±2%）直接放行。
async function confirmSquare(path: string): Promise<boolean> {
  try {
    const info = await Taro.getImageInfo({ src: path })
    const w = info.width || 0
    const h = info.height || 0
    if (!w || !h || Math.abs(w - h) / Math.max(w, h) <= 0.02) return true
    const res = await Taro.showModal({
      title: '建议使用方图（1:1）',
      content: `当前图片 ${w}×${h}。非方图头像在分享卡片、列表圆形头像里会被裁切，可能显示不完整。`,
      confirmText: '继续使用',
      cancelText: '重新选择',
    })
    return Boolean(res.confirm)
  } catch {
    // 取不到尺寸时不阻塞上传
    return true
  }
}

// 图片上传：申请预签名 → 上传 → 回填 file_id（JPG/PNG，大小上限由后台配置），并以缩略图预览。
export default function Uploader({ label, value, max = 1, required, square, onChange }: UploaderProps) {
  const [busy, setBusy] = useState(false)
  const [urls, setUrls] = useState<Record<string, string>>({})
  const [maxSize, setMaxSize] = useState(DEFAULT_MAX_SIZE)

  useEffect(() => {
    let alive = true
    void api
      .mediaLimits()
      .then((res) => {
        if (alive && res.max_bytes > 0) setMaxSize(res.max_bytes)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [])

  // 已上传但本地没有预览的（如从服务端回填的历史图片）→ 换签名 URL
  useEffect(() => {
    const missing = value.filter((id) => !urls[id])
    if (missing.length === 0) return
    let alive = true
    void Promise.all(
      missing.map((id) =>
        mediaURL(id)
          .then((url) => [id, url] as const)
          .catch(() => null),
      ),
    ).then((pairs) => {
      if (!alive) return
      setUrls((prev) => {
        const next = { ...prev }
        for (const pair of pairs) if (pair) next[pair[0]] = pair[1]
        return next
      })
    })
    return () => {
      alive = false
    }
  }, [value, urls])

  const pick = async () => {
    if (value.length >= max) {
      Taro.showToast({ title: `最多 ${max} 张`, icon: 'none' })
      return
    }
    setBusy(true)
    try {
      await ensureLogin()
      // sizeType: ['compressed'] —— 微信先压到长边 ~1080、质量 60 再交给我们，
      // 避免 5MB 原图直传（流量、上传耗时、后续列表首屏都受影响）。
      const chosen = await Taro.chooseImage({ count: max - value.length, sizeType: ['compressed'] })
      const ids = [...value]
      const previews: Record<string, string> = {}
      for (const file of chosen.tempFiles ?? []) {
        const path = file.path
        const contentType = contentTypeOf(path) ?? file.type
        if (contentType !== 'image/jpeg' && contentType !== 'image/png') {
          Taro.showToast({ title: '仅支持 JPG/PNG', icon: 'none' })
          continue
        }
        if (file.size > maxSize) {
          Taro.showToast({ title: `图片需 ≤${Math.round(maxSize / 1024 / 1024)}MB`, icon: 'none' })
          continue
        }
        // 头像/Logo 需要 1:1：非方图在分享卡片里会被裁切，先明确提示并允许重选
        if (square) {
          const ok = await confirmSquare(path)
          if (!ok) continue
        }
        const fileID = await uploadMedia(path)
        ids.push(fileID)
        previews[fileID] = path // 先用本地临时文件立即出图，避免等远端
      }
      setUrls((prev) => ({ ...prev, ...previews }))
      onChange(ids)
    } catch {
      Taro.showToast({ title: '上传失败，请重试', icon: 'none' })
    } finally {
      setBusy(false)
    }
  }

  const remove = (id: string) => onChange(value.filter((v) => v !== id))

  const preview = (id: string) => {
    const list = value.map((v) => urls[v]).filter((u): u is string => !!u)
    if (!list.length) return
    void Taro.previewImage({ current: urls[id], urls: list })
  }

  return (
    <View className="form-field">
      <View className="form-field__head">
        <Text className="form-field__label">
          {label}
          {required ? <Text className="form-field__req">*</Text> : null}
        </Text>
        {square ? <Text className="form-field__hint">建议 1:1 方图（分享卡片与圆形头像按方图裁切）</Text> : null}
      </View>
      <View className="uploader">
        {value.map((id) => (
          <View key={id} className="uploader__item">
            {urls[id] ? (
              <Image className="uploader__thumb" src={urls[id]} mode="aspectFill" onClick={() => preview(id)} />
            ) : (
              <Text className="uploader__hint">已上传</Text>
            )}
            <Text
              className="uploader__del"
              onClick={(e) => {
                e.stopPropagation()
                remove(id)
              }}
            >
              ×
            </Text>
          </View>
        ))}
        {value.length < max ? (
          <View className="uploader__add" onClick={() => void pick()}>
            <Text className="uploader__plus">{busy ? '…' : '+'}</Text>
          </View>
        ) : null}
      </View>
    </View>
  )
}
