import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { Image, Swiper, SwiperItem, View } from '@tarojs/components'
import { mediaURLs } from '../services/media'

export default function ContentMedia({
  fields,
  kind,
  cover,
}: {
  fields: Record<string, unknown>
  kind: string
  cover?: string
}) {
  const [urls, setUrls] = useState<string[]>([])
  const raw: string[] = []
  for (const key of ['image_file_ids', 'carousel_file_ids']) {
    const v = fields[key]
    if (Array.isArray(v)) raw.push(...v.map((x) => String(x)))
  }
  if (raw.length === 0 && fields.poster_file_id) raw.push(String(fields.poster_file_id))
  if (raw.length === 0 && fields.cover_file_id) raw.push(String(fields.cover_file_id))
  if (raw.length === 0 && cover) raw.push(String(cover))
  const key = raw.join(',')
  useEffect(() => {
    let alive = true
    if (raw.length === 0) {
      setUrls([])
      return
    }
    void mediaURLs(raw.slice(0, 6)).then((list) => {
      if (alive) setUrls(list.filter((u): u is string => Boolean(u)))
    })
    return () => {
      alive = false
    }
  }, [key])
  if (urls.length === 0) return null
  const preview = (current: string) => {
    void Taro.previewImage({ current, urls })
  }
  if (urls.length === 1) {
    return (
      <View className={`detail-media detail-media--${kind}`}>
        <Image className="detail-media__img" src={urls[0]} mode="aspectFill" onClick={() => preview(urls[0])} />
      </View>
    )
  }
  return (
    <Swiper className="detail-media__swiper" circular indicatorDots autoplay={false}>
      {urls.map((u) => (
        <SwiperItem key={u}>
          <Image className="detail-media__img" src={u} mode="aspectFill" onClick={() => preview(u)} />
        </SwiperItem>
      ))}
    </Swiper>
  )
}
