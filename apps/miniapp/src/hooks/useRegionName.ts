import { useEffect, useState } from 'react'
import { api } from '../services/request'

const cache = new Map<string, string>()

// 区域编码转中文名（带进程内缓存，避免列表逐项重复请求）。
export function useRegionName(code?: string): string {
  const [name, setName] = useState(() => (code ? (code === '0' ? '全国' : cache.get(code) ?? '') : ''))
  useEffect(() => {
    if (!code) {
      setName('')
      return
    }
    if (code === '0') {
      setName('全国')
      return
    }
    const hit = cache.get(code)
    if (hit) {
      setName(hit)
      return
    }
    let alive = true
    void api
      .listDict('region', undefined, code)
      .then((res) => {
        const found = (res.items ?? []).find((x) => x.code === code)
        if (!found?.name) return
        cache.set(code, found.name)
        if (alive) setName(found.name)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [code])
  return name
}
