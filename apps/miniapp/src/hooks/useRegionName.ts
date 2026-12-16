import { useEffect, useState } from 'react'
import { ensureDictNames, lookupDictName, subscribeDict } from '../services/dictCache'

// 行政区划编码按「省 / 市 / 区」补全上级名称：
// - 110105 → 110000 / 110100 / 110105 → 北京市/朝阳区（跳过“市辖区”占位）
// - 440106 → 440000 / 440100 / 440106 → 广东省/广州市/天河区
// - 440100 → 440000 / 440100 → 广东省/广州市
// - 440000 → 广东省
// 仅选择到省/市时保留到最后一级，不凭空补下级。
const CITY_PLACEHOLDERS = new Set(['市辖区', '县', '省直辖县级行政区划', '自治区直辖县级行政区划'])

export function regionPathCodes(code?: string): string[] {
  const c = (code ?? '').trim()
  if (!c || c === '0') return []
  if (!/^\d{6}$/.test(c)) return [c]
  const province = c.slice(0, 2) + '0000'
  const city = c.slice(0, 4) + '00'
  if (c === province) return [c]
  if (c === city) return [province, c]
  return [province, city, c]
}

function resolveRegionPath(code?: string): string {
  if (code === '0') return '全国'
  if (!code) return ''
  const codes = regionPathCodes(code)
  const parts: string[] = []
  codes.forEach((c, idx) => {
    const name = lookupDictName('region', c)
    if (!name) return
    if (idx === 1 && codes.length > 1 && CITY_PLACEHOLDERS.has(name)) return
    parts.push(name)
  })
  return parts.join('/')
}

// 区域编码转中文全路径名。与 useDictName 共用 dictCache：整屏区域码合并成一次请求。
export function useRegionName(code?: string): string {
  const [name, setName] = useState(() => resolveRegionPath(code))

  useEffect(() => {
    if (!code) {
      setName('')
      return
    }
    if (code === '0') {
      setName('全国')
      return
    }
    setName(resolveRegionPath(code))
    ensureDictNames('region', regionPathCodes(code))
    return subscribeDict('region', () => setName(resolveRegionPath(code)))
  }, [code])

  return name
}
