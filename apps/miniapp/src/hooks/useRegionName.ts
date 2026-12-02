import { useEffect, useState } from 'react'
import { ensureDictNames, lookupDictName, subscribeDict } from '../services/dictCache'

// 区域编码转中文名。与 useDictName 共用 dictCache：整屏区域码合并成一次请求。
export function useRegionName(code?: string): string {
  const resolve = (c?: string) => (c === '0' ? '全国' : lookupDictName('region', c))
  const [name, setName] = useState(() => resolve(code))

  useEffect(() => {
    if (!code) {
      setName('')
      return
    }
    if (code === '0') {
      setName('全国')
      return
    }
    setName(resolve(code))
    ensureDictNames('region', [code])
    return subscribeDict('region', () => setName(resolve(code)))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [code])

  return name
}
