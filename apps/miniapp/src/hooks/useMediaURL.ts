import { useEffect, useState } from 'react'
import { mediaURL } from '../services/media'

// 文件 ID → 短时签名 URL（列表内复用 media 缓存）。
// 首次失败时延迟重试一次（弱网/限流导致的偶发加载失败）。
export function useMediaURL(id?: string): string {
  const [url, setUrl] = useState('')
  useEffect(() => {
    let alive = true
    let timer: ReturnType<typeof setTimeout> | null = null
    if (!id) {
      setUrl('')
      return
    }
    const load = (retry: boolean) => {
      void mediaURL(id)
        .then((u) => {
          if (alive) setUrl(u)
        })
        .catch(() => {
          if (alive && retry) {
            timer = setTimeout(() => load(false), 800)
          }
        })
    }
    load(true)
    return () => {
      alive = false
      if (timer) clearTimeout(timer)
    }
  }, [id])
  return url
}
