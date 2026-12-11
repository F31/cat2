import { fontClass } from '../../services/font'
import { useEffect, useRef, useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button, Image } from '@tarojs/components'
import type { FeedbackItem } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { mediaURLs } from '../../services/media'
import FormField from '../../components/FormField'
import Uploader from '../../components/Uploader'
import StateView from '../../components/StateView'
import VoiceInput from '../../components/VoiceInput'

const CATEGORIES = [
  { value: 'bug', label: '故障/Bug' },
  { value: 'feature', label: '功能需求' },
  { value: 'experience', label: '体验建议' },
  { value: 'other', label: '其他' },
]

const STATUS_LABEL: Record<number, string> = { 0: '待处理', 1: '处理中', 2: '已解决', 3: '已关闭' }
const CATEGORY_LABEL: Record<string, string> = {
  bug: '故障/Bug',
  feature: '功能需求',
  experience: '体验建议',
  other: '其他',
}

// 用户反馈：提交 Bug/需求/建议，并查看自己的反馈与处理结果。
export default function Feedback() {
  const [category, setCategory] = useState('bug')
  const [content, setContent] = useState('')
  const [contact, setContact] = useState('')
  const [images, setImages] = useState<string[]>([])
  const [items, setItems] = useState<FeedbackItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [saving, setSaving] = useState(false)
  // 语音输入：记录光标位置、插入前快照（5s 内可撤销）
  const [cursor, setCursor] = useState(0)
  const [undo, setUndo] = useState<string | null>(null)
  const [imgUrls, setImgUrls] = useState<Record<string, string>>({})
  const undoTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  // 语音识别可能在 onStop 后被重复回调：短时间内相同文本只插入一次
  const lastVoice = useRef<{ text: string; at: number }>({ text: "", at: 0 })

  useEffect(() => {
    return () => {
      if (undoTimer.current) clearTimeout(undoTimer.current)
    }
  }, [])

  const insertVoiceText = (raw: string) => {
    const now = Date.now()
    if (lastVoice.current.text === raw && now - lastVoice.current.at < 1500) return
    lastVoice.current = { text: raw, at: now }
    const text = content
    const pos = Math.max(0, Math.min(cursor || text.length, text.length))
    const chars = Array.from(raw)
    const room = Math.max(0, 1000 - Array.from(text).length)
    if (room === 0) {
      Taro.showToast({ title: '已达 1000 字上限', icon: 'none' })
      return
    }
    const inserted = chars.slice(0, room).join('')
    const next = text.slice(0, pos) + inserted + text.slice(pos)
    setUndo(text)
    setContent(next)
    setCursor(pos + inserted.length)
    if (chars.length > room) {
      Taro.showToast({ title: '已达 1000 字上限，部分内容未插入', icon: 'none' })
    }
    if (undoTimer.current) clearTimeout(undoTimer.current)
    undoTimer.current = setTimeout(() => setUndo(null), 5000)
  }

  const undoInsert = () => {
    if (undo === null) return
    setContent(undo)
    setCursor(undo.length)
    setUndo(null)
    if (undoTimer.current) clearTimeout(undoTimer.current)
  }

  const load = async () => {
    setLoading(true)
    try {
      await ensureLogin()
      const res = await api.myFeedback()
      const list = res.items ?? []
      setItems(list)
      setError(false)
      void resolveImages(list)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  // 反馈图片缩略图：批量换签名 URL（失败的单张留空，不影响整块渲染）
  async function resolveImages(list: FeedbackItem[]) {
    const ids = Array.from(new Set(list.flatMap((it) => it.image_file_ids ?? [])))
    if (ids.length === 0) return
    const urls = await mediaURLs(ids)
    const next: Record<string, string> = {}
    ids.forEach((id, i) => {
      const url = urls[i]
      if (url) next[id] = url
    })
    setImgUrls((prev) => ({ ...prev, ...next }))
  }

  function previewImages(ids: string[], current: string) {
    const urls = ids.map((id) => imgUrls[id]).filter((u): u is string => !!u)
    if (urls.length === 0) return
    void Taro.previewImage({ current: imgUrls[current], urls })
  }

  useDidShow(() => {
    void load()
  })

  const submit = async () => {
    const text = content.trim()
    if (text.length < 5) {
      Taro.showToast({ title: '请至少填写 5 个字描述问题', icon: 'none' })
      return
    }
    setSaving(true)
    try {
      await ensureLogin()
      await api.createFeedback({
        category,
        content: text,
        contact: contact.trim() || undefined,
        image_file_ids: images.length > 0 ? images : undefined,
      })
      Taro.showToast({ title: '提交成功，感谢反馈', icon: 'success' })
      setContent('')
      setContact('')
      setImages([])
      setUndo(null)
      setCursor(0)
      void load()
    } catch (e) {
      Taro.showToast({ title: e instanceof Error ? e.message : '提交失败，请重试', icon: 'none' })
    } finally {
      setSaving(false)
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="feedback-form">
        <Text className="feedback-form__title">提交反馈</Text>
        <Text className="form-field__label">问题类型</Text>
        <View className="tabs">
          {CATEGORIES.map((c) => (
            <Text
              key={c.value}
              className={category === c.value ? 'tabs__item tabs__item--active' : 'tabs__item'}
              onClick={() => setCategory(c.value)}
            >
              {c.label}
            </Text>
          ))}
        </View>
        <FormField
          label="问题描述"
          required
          multiline
          value={content}
          placeholder="请描述遇到的问题、使用场景或希望增加的功能（5–1000 字）"
          onChange={setContent}
          onCursor={setCursor}
          labelExtra={<VoiceInput onText={insertVoiceText} disabled={saving} />}
        />
        {undo !== null ? (
          <View className="voice-undo" onClick={undoInsert}>
            <Text className="voice-undo__text">已插入语音文字 · 撤销</Text>
          </View>
        ) : null}
        <FormField label="联系方式" value={contact} placeholder="手机号/微信号（选填，便于回访）" onChange={setContact} />
        <Uploader label="图片（选填，最多 3 张）" max={3} value={images} onChange={setImages} />
        <Button className="btn-primary" loading={saving} onClick={() => void submit()}>
          提交反馈
        </Button>
      </View>

      <Text className="feedback-list__title">我的反馈</Text>
      <StateView loading={loading} error={error} empty={!error && items.length === 0} emptyText="还没有提交过反馈" onRetry={() => void load()}>
        {items.map((it) => (
          <View key={it.id} className="feedback-card">
            <View className="feedback-card__head">
              <Text className="feedback-card__cat">{CATEGORY_LABEL[it.category] ?? it.category}</Text>
              <Text className={`feedback-card__status feedback-card__status--${it.status}`}>
                {STATUS_LABEL[it.status] ?? it.status}
              </Text>
            </View>
            <Text className="feedback-card__content">{it.content}</Text>
            {it.image_file_ids && it.image_file_ids.length > 0 ? (
              <View className="feedback-card__thumbs">
                {it.image_file_ids.slice(0, 3).map((id) =>
                  imgUrls[id] ? (
                    <Image
                      key={id}
                      className="feedback-card__thumb"
                      src={imgUrls[id]}
                      mode="aspectFill"
                      onClick={() => previewImages(it.image_file_ids ?? [], id)}
                    />
                  ) : (
                    <View key={id} className="feedback-card__thumb feedback-card__thumb--pending" />
                  ),
                )}
              </View>
            ) : null}
            <Text className="feedback-card__time">{String(it.created_at).slice(0, 19).replace('T', ' ')}</Text>
            {it.reply ? (
              <View className="feedback-card__reply">
                <Text className="feedback-card__reply-label">官方回复</Text>
                <Text className="feedback-card__reply-text">{it.reply}</Text>
              </View>
            ) : null}
          </View>
        ))}
      </StateView>
    </View>
  )
}
