import { useEffect, useState } from 'react'
import { mediaURL } from '../services/media'

// 文件 ID → 短时签名 URL（列表内复用 media 缓存）。
export function useMediaURL(id?: string): string {
  const [url, setUrl] = useState('')
  useEffect(() => {
    let alive = true
    if (!id) {
      setUrl('')
      return
    }
    void mediaURL(id)
      .then((u) => {
        if (alive) setUrl(u)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [id])
  return url
}
