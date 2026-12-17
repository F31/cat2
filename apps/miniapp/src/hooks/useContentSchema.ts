import { useEffect, useState } from 'react'
import type { ContentKindSchema } from '@catcube/api-client'
import { fetchContentSchemas, getCachedContentSchemas } from '../services/contentSchema'

// 页面级订阅：优先拿到模块缓存，没有缓存时共享一次请求。
export function useContentSchemas(): Record<string, ContentKindSchema> {
  const [schemas, setSchemas] = useState<Record<string, ContentKindSchema>>(() => getCachedContentSchemas())

  useEffect(() => {
    let alive = true
    void fetchContentSchemas()
      .then((next) => {
        if (alive) setSchemas(next)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [])

  return schemas
}
