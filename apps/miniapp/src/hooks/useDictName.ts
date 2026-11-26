import { useEffect, useState } from 'react'
import { api } from '../services/request'

const cache = new Map<string, string>()
const pending = new Map<string, Promise<string>>()

// 字典编码转中文名（如 find_project → 找项目），带进程内缓存 + 并发去重。
export function useDictName(dimension: string, code?: string): string {
  const key = code ? `${dimension}:${code}` : ''
  const [name, setName] = useState(() => (key ? cache.get(key) ?? '' : ''))
  useEffect(() => {
    if (!code) {
      setName('')
      return
    }
    const hit = cache.get(key)
    if (hit) {
      setName(hit)
      return
    }
    let alive = true
    let p = pending.get(key)
    if (!p) {
      p = api
        .listDict(dimension, undefined, code)
        .then((res) => {
          const found = (res.items ?? []).find((x) => x.code === code)
          const value = found?.name ?? ''
          if (value) cache.set(key, value)
          return value
        })
        .finally(() => pending.delete(key))
      pending.set(key, p)
    }
    void p
      .then((value) => {
        if (alive && value) setName(value)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [dimension, code, key])
  return name
}
