import type { ReactNode } from 'react'
import { View, Text } from '@tarojs/components'

export const LEVEL_LABEL: Record<number, string> = { 1: 'VIP 会员', 2: 'SVIP 会员', 3: 'SVIP 会员' }
export const SIGNUP_KINDS = new Set(['event', 'meeting'])
export const TIMED_KEYS = new Set([
  'start_at',
  'end_at',
  'location',
  'venue_point',
  'participant_limit',
  'participant_count',
  'signup_method',
  'poster_file_id',
  'intro',
])
export const HIDDEN_FIELDS = new Set(['warehouse_status'])
export const MEDIA_KEYS = new Set(['image_file_ids', 'carousel_file_ids', 'poster_file_id', 'cover_file_id'])

export function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <View className="detail-block">
      <Text className="detail-block__title">{title}</Text>
      <Text className="detail-block__body">{children}</Text>
    </View>
  )
}
