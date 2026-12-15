import { View, Text, Image } from '@tarojs/components'
import type { DiscoveryCard } from '@catcube/api-client'
import { useRegionName } from '../hooks/useRegionName'
import { useDictName } from '../hooks/useDictName'
import { useMediaURL } from '../hooks/useMediaURL'

const DEFAULT_AVATAR = require('../assets/default-avatar.png')

interface PersonCardProps {
  card: DiscoveryCard
  showScore?: boolean
  onClick?: (card: DiscoveryCard) => void
}

// 个人/企业名片卡：上区头像+资料，下区浅灰底两行标签。
export default function PersonCard({ card, showScore: forceScore, onClick }: PersonCardProps) {
  const isOrg = card.type === 'org'
  const avatarURL = useMediaURL(typeof card.avatar === 'string' ? card.avatar : '')
  const regionName = useRegionName(card.region)
  const score = Number(card.score) || 0
  const showScore = forceScore || score > 0

  const rawSub = String(card.owner_sub || '')
  const [company, jobTitle] = rawSub.split('·').map((s) => s.trim())
  const level = Number(card.member_level) || 0

  return (
    <View className="person-card" onClick={() => onClick?.(card)}>
      <View className="person-card__top">
        <View className="person-card__avatar">
          <Image className="person-card__avatar-img" src={avatarURL || DEFAULT_AVATAR} mode="aspectFill" />
        </View>
        <View className="person-card__body">
          <View className="person-card__name-row">
            <Text className="person-card__name">{card.title || '未命名'}</Text>
            <Text className="person-card__company">{company || (isOrg ? card.owner_sub : '')}</Text>
            {jobTitle ? <Text className="person-card__job">{jobTitle}</Text> : null}
          </View>
          {Array.isArray(card.cert_labels) && card.cert_labels.length > 0 ? (
            <View className="person-card__meta-row">
              {/* 已通过认证：个人认证 / 个人组织认证 / 企业认证等 */}
              {card.cert_labels.slice(0, 4).map((l) => (
                <Text key={`cert-${l}`} className="person-card__member person-card__cert">
                  {l}
                </Text>
              ))}
            </View>
          ) : null}
          {card.owner_association || level > 0 ? (
            <View className="person-card__meta-row">
              {card.owner_association ? <Text className="person-card__assoc">{card.owner_association}</Text> : null}
              {/* VIP 展示：广场卡片对会员统一展示标识（个人 VIP / 会员企业） */}
              {level > 0 ? <Text className="person-card__member">{isOrg ? '会员企业' : 'VIP'}</Text> : null}
            </View>
          ) : null}
          {Array.isArray(card.cert_marks) && card.cert_marks.length > 0 ? (
            <Text className="person-card__region" style={{ color: '#9A6B00' }}>
              {card.cert_marks.join(' ｜ ')}
            </Text>
          ) : null}
          <Text className="person-card__region">{card.region ? regionName || card.region : '—'}</Text>
        </View>
        {showScore ? (
          <View className="person-card__score">
            <Text className="person-card__score-num">{Math.round(score)}</Text>
            <Text className="person-card__score-label">匹配分</Text>
          </View>
        ) : null}
      </View>

      <View className="person-card__tags">
        <View className="person-card__tag-row">
          {Array.isArray(card.industry) && card.industry.length > 0 ? (
            <View className="person-card__group">
              <Text className="person-card__prefix person-card__prefix--industry">行业：</Text>
              {card.industry.slice(0, 3).map((c) => (
                <DictTag key={`i-${c}`} dimension="industry" code={c} tone="industry" />
              ))}
            </View>
          ) : null}
          {Array.isArray(card.offer) && card.offer.length > 0 ? (
            <View className="person-card__group">
              <Text className="person-card__prefix person-card__prefix--offer">供：</Text>
              {card.offer.slice(0, 2).map((c) => (
                <DictTag key={`o-${c}`} dimension="cooperation_supply" code={c} tone="offer" />
              ))}
            </View>
          ) : null}
          {Array.isArray(card.need) && card.need.length > 0 ? (
            <View className="person-card__group">
              <Text className="person-card__prefix person-card__prefix--need">需：</Text>
              {card.need.slice(0, 2).map((c) => (
                <DictTag key={`n-${c}`} dimension="cooperation_demand" code={c} tone="need" />
              ))}
            </View>
          ) : null}
        </View>

        {card.owner_advantage || card.owner_identity ? (
          <View className="person-card__tag-row">
            {card.owner_advantage ? (
              <View className="person-card__group">
                <Text className="person-card__prefix person-card__prefix--advantage">优势：</Text>
                <Text className="person-card__value">{card.owner_advantage}</Text>
              </View>
            ) : null}
            {card.owner_identity ? (
              <View className="person-card__group">
                <Text className="person-card__prefix person-card__prefix--identity">身份：</Text>
                <Text className="person-card__value">{card.owner_identity}</Text>
              </View>
            ) : null}
          </View>
        ) : null}
      </View>
    </View>
  )
}

function DictTag({ dimension, code, tone }: { dimension: string; code: string; tone: 'need' | 'offer' | 'industry' }) {
  const name = useDictName(dimension, code)
  return (
    <Text className={`person-card__tag person-card__tag--${tone}`}>{name || code}</Text>
  )
}
