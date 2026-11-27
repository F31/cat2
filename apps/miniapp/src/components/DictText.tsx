import { Text } from '@tarojs/components'
import { useDictName } from '../hooks/useDictName'

/** 字典码值渲染，未知码回退原值。 */
export default function DictText({ dimension, code }: { dimension: string; code: string }) {
  const name = useDictName(dimension, code)
  return <Text className="chip chip--tag">{name || code}</Text>
}
