import Taro from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import type { SignupState } from '@catcube/api-client'
import { timedInfo } from '../../utils/contentTime'
import { SIGNUP_KINDS } from './detailShared'

interface Props {
  loggedIn: boolean
  kind: string
  fields: Record<string, unknown>
  contentId: string
  previewOnly: boolean
  signup: SignupState | null
  signupEnded: boolean
  isOwner: boolean
  onToggleSignup: () => void
}

// 活动/会议报名区：把报名状态判断和报名操作从详情页主体中独立出来。
export default function SignupPanel({
  loggedIn,
  kind,
  fields,
  contentId,
  previewOnly,
  signup,
  signupEnded,
  isOwner,
  onToggleSignup,
}: Props) {
  if (!loggedIn || !SIGNUP_KINDS.has(kind)) return null
  const displayCount = signup?.count ?? Number(fields.participant_count ?? 0)
  const displayLimit = signup?.limit ?? Number(fields.participant_limit ?? 0)
  const full = (signup?.limit ?? 0) > 0 && (signup?.count ?? 0) >= (signup?.limit ?? 0)
  return (
    <View className="detail-block">
      <Text className="detail-block__title">活动信息</Text>
      <Text className="detail-block__body">{timedInfo(fields)}</Text>
      <Text className="detail-block__body" style={{ marginTop: '12px' }}>
        已报名 {displayCount} 人{displayLimit > 0 ? ` / 上限 ${displayLimit} 人` : ''}
      </Text>
      {!previewOnly ? (
        <Button
          className="btn-primary"
          style={{ marginTop: '20px' }}
          disabled={!signup?.signed_up && (signupEnded || full)}
          onClick={onToggleSignup}
        >
          {signup?.signed_up ? '已报名，取消报名' : signupEnded ? '报名已截止' : full ? '名额已满' : '报名参加'}
        </Button>
      ) : null}
      {isOwner ? (
        <Button
          className="btn-secondary"
          style={{ marginTop: '16px' }}
          onClick={() => Taro.navigateTo({ url: `/pages/content/signups?id=${contentId}` })}
        >
          查看报名名单
        </Button>
      ) : null}
    </View>
  )
}
