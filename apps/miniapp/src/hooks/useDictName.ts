import { useEffect, useState } from 'react'
import { ensureDictNames, lookupDictName, subscribeDict } from '../services/dictCache'

// 字典编码转中文名（如 find_project → 找项目）。
// 名称解析走 dictCache 的「按维度微批 + 本地缓存」：整屏卡片只发一次请求，
// 不再每个 code 一次请求（原实现 20 张卡会累积 40~80 个请求）。
export function useDictName(dimension: string, code?: string): string {
  const [name, setName] = useState(() => lookupDictName(dimension, code))

  useEffect(() => {
    if (!dimension || !code) {
      setName('')
      return
    }
    setName(lookupDictName(dimension, code))
    ensureDictNames(dimension, [code])
    return subscribeDict(dimension, () => setName(lookupDictName(dimension, code)))
  }, [dimension, code])

  return name
}
