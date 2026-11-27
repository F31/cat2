import type { ReactNode } from 'react'
import { View } from '@tarojs/components'
import DictText from '../components/DictText'

const DICT_FIELD: Record<string, string> = {
  need_codes: 'cooperation_demand',
  offer_codes: 'cooperation_supply',
  cooperation_demand: 'cooperation_demand',
  cooperation_supply: 'cooperation_supply',
  industry_codes: 'industry',
  industry: 'industry',
}

/** 内容字段展示：字典码、金额、图片数量与普通值统一格式化。 */
export function formatField(key: string, v: unknown): ReactNode {
  const dimension = DICT_FIELD[key]
  if (dimension) {
    if (Array.isArray(v) && v.length > 0) {
      return (
        <View className="chips">
          {v.map((c) => (
            <DictText key={String(c)} dimension={dimension} code={String(c)} />
          ))}
        </View>
      )
    }
    if (typeof v === 'string' && v) return <DictText dimension={dimension} code={v} />
  }
  if (key === 'amount_wan') return `${String(v)} 万`
  if (key === 'carousel_file_ids' && Array.isArray(v)) return v.length > 0 ? `已上传 ${v.length} 张图片` : '未上传'
  if (typeof v === 'string' || typeof v === 'number') return String(v)
  if (Array.isArray(v)) return v.join('、')
  return JSON.stringify(v)
}
