import { useEffect, useState } from 'react'
import { View, Text, Image, Swiper, SwiperItem } from '@tarojs/components'
import type { DiscoveryCard } from '@catcube/api-client'
import { useRegionName } from '../hooks/useRegionName'
import { useDictName } from '../hooks/useDictName'
import { useMediaURL } from '../hooks/useMediaURL'
import { mediaURLs } from '../services/media'
import PersonCard from './PersonCard'

const TYPE_LABEL: Record<string, string> = {
  user: '个人',
  org: '企业',
  'content.project': '项目',
  'content.product': '产品',
  'content.meeting': '会议',
  'content.event': '活动',
}

const DEFAULT_AVATAR = require('../assets/default-avatar.png')

const META_FIELDS: Record<string, Array<[string, string]>> = {
  project: [
    ['project_type', '类型'],
    ['cooperation_mode', '合作方式'],
    ['budget_text', '预算'],
  ],
  product: [
    ['category', '分类'],
    ['brand', '品牌'],
    ['unit_price_text', '单价'],
    ['supply_cycle', '周期'],
  ],
  meeting: [
    ['start_at', '时间'],
    ['location', '地点'],
    ['host', '主办'],
    ['participant_count', '人数'],
  ],
  event: [
    ['start_at', '时间'],
    ['location', '地点'],
    ['host', '主办'],
    ['participant_count', '人数'],
  ],
}

function fmtMeta(key: string, raw: unknown): string {
  const value = String(raw ?? '')
  if (key === 'start_at' || key === 'end_at') {
    const s = value.slice(5, 16).replace('T', ' ')
    return s || value
  }
  if (key === 'participant_count') return `${value} 人`
  return value
}

function eventStatus(meta: Record<string, unknown>): string {
  const start = meta.start_at ? new Date(String(meta.start_at)).getTime() : 0
  const end = meta.end_at ? new Date(String(meta.end_at)).getTime() : 0
  const now = Date.now()
  if (start && start > now) return '未开始'
  if (end && end < now) return '已结束'
  return '进行中'
}

export interface ContentCardProps {
  card: DiscoveryCard
  showScore?: boolean
  onClick?: (card: DiscoveryCard) => void
}

// 六类卡片：人/企业用头像 + 名片式字段；项目/产品/会议/活动用类别标签 + 内容字段。
export default function ContentCard({ card, showScore: forceScore, onClick }: ContentCardProps) {
  const score = Number(card.score) || 0
  const showScore = forceScore || score > 0
  const type = typeof card.type === 'string' ? card.type : ''
  const kind = type.startsWith('content.') ? type.slice('content.'.length) : type
  const ownerOrgs = Array.isArray(card.owner_orgs) ? card.owner_orgs : []
  const primaryOwnerOrg = ownerOrgs[0]
  const primaryOwnerColor = primaryOwnerOrg?.verified ? '#2563EB' : '#9CA3AF'
  const isPerson = type === 'user' || type === 'org'
  const isEvent = type === 'content.event' || type === 'content.meeting'
  const isCommerce = kind === 'project' || kind === 'product'
  const regionName = useRegionName(card.region)
  const typeLabel = TYPE_LABEL[type] ?? type
  const need = Array.isArray(card.need) ? card.need : []
  const offer = Array.isArray(card.offer) ? card.offer : []
  const industry = Array.isArray(card.industry) ? card.industry : []
  const meta = card.meta && typeof card.meta === 'object' ? card.meta : {}
  const metaFields = (META_FIELDS[kind] ?? []).filter(([k]) => meta[k])
  const coverID = typeof card.cover === 'string' ? card.cover : ''
  const avatarID = typeof card.avatar === 'string' ? card.avatar : ''
  const avatarURL = useMediaURL(avatarID)
  const images = Array.isArray(card.images) ? card.images : []
  const visualIDs = images.length > 0 ? images : coverID ? [coverID] : []
  const statusText = isEvent ? eventStatus(meta) : ''
  const statusKey = statusText === '进行中' ? 'ongoing' : statusText === '未开始' ? 'upcoming' : 'ended'

  if (isPerson) {
    return <PersonCard card={card} showScore={forceScore} onClick={onClick} />
  }

  return (
    <View className="content-card" onClick={() => onClick?.(card)}>
      {isPerson ? (
        <>
          <View className="content-card__profile">
            <View className="content-card__avatar-ring">
              {avatarURL ? (
                <Image className="content-card__avatar-img" src={avatarURL} mode="aspectFill" />
              ) : (
                <Image className="content-card__avatar-img" src={DEFAULT_AVATAR} mode="aspectFill" />
              )}
            </View>
            <View className="content-card__profile-body">
              <View className="content-card__name-row">
                <Text className="content-card__kind-label">{typeLabel}</Text>
                <Text className="content-card__name">{card.title || '未命名'}</Text>
                {card.owner_sub ? <Text className="content-card__company">{card.owner_sub}</Text> : null}
                {showScore ? (
                  <View className="content-card__score">
                    <Text className="content-card__score-num">{Math.round(score)}</Text>
                    <Text className="content-card__score-label">匹配度</Text>
                  </View>
                ) : null}
              </View>
              {card.owner_association ? <Text className="content-card__assoc">{card.owner_association}</Text> : null}
              <Text className="content-card__region">{card.region ? regionName || card.region : '—'}</Text>
              {type === 'org' && card.member_level > 0 ? <Text className="content-card__org-tag">会员企业</Text> : null}
            </View>
          </View>

          <View className="content-card__tagline">
            {industry.length > 0 ? (
              <View className="content-card__pill">
                <Text className="content-card__pill-label content-card__pill-label--industry">行业：</Text>
                {industry.slice(0, 3).map((t) => (
                  <DictTag key={`ind-${t}`} dimension="industry" code={t} tone="industry" />
                ))}
              </View>
            ) : null}
            {offer.length > 0 ? (
              <View className="content-card__pill">
                <Text className="content-card__pill-label content-card__pill-label--offer">供：</Text>
                {offer.slice(0, 2).map((t) => (
                  <DictTag key={`offer-${t}`} dimension="cooperation_supply" code={t} tone="offer" />
                ))}
              </View>
            ) : null}
            {need.length > 0 ? (
              <View className="content-card__pill">
                <Text className="content-card__pill-label content-card__pill-label--need">需：</Text>
                {need.slice(0, 2).map((t) => (
                  <DictTag key={`need-${t}`} dimension="cooperation_demand" code={t} tone="need" />
                ))}
              </View>
            ) : null}
            {card.owner_advantage ? (
              <View className="content-card__pill">
                <Text className="content-card__pill-label content-card__pill-label--advantage">优势：</Text>
                <Text className="content-card__pill-value">{card.owner_advantage}</Text>
              </View>
            ) : null}
            {card.owner_identity ? (
              <View className="content-card__pill">
                <Text className="content-card__pill-label content-card__pill-label--identity">身份：</Text>
                <Text className="content-card__pill-value">{card.owner_identity}</Text>
              </View>
            ) : null}
          </View>
        </>
      ) : (
        <>
          <View className="content-card__publisher">
            <Image className="content-card__publisher-avatar" src={avatarURL || DEFAULT_AVATAR} mode="aspectFill" />
            <Text className="content-card__publisher-name">
              {isEvent ? card.owner_org || card.owner_name || '平台用户' : card.owner_name || '平台用户'}
            </Text>
            {isEvent ? <Text className="content-card__publisher-tag">主办</Text> : null}
            {!isEvent && card.owner_sub ? (
              <Text className="content-card__publisher-sub" style={{ color: primaryOwnerOrg ? primaryOwnerColor : undefined }}>
                {card.owner_sub}
                {primaryOwnerOrg ? ` · ${primaryOwnerOrg.verified ? '已认证' : '未认证'}` : ''}
              </Text>
            ) : null}
          </View>

          <View className="content-card__title-row">
            <View className={`content-type content-type--${kind}`}>
              <Text className="content-type__text">{typeLabel}</Text>
            </View>
            {isEvent ? <Text className={`event-status event-status--${statusKey}`}>{statusText}</Text> : null}
            <Text className="content-card__title">{card.title || '未命名'}</Text>
            {showScore ? (
              <View className="content-card__score">
                <Text className="content-card__score-num">{Math.round(score)}</Text>
                <Text className="content-card__score-label">匹配度</Text>
              </View>
            ) : null}
          </View>

          <View className="content-card__fields">
            {metaFields.map(([key, label]) => (
              <View className="content-card__field" key={key}>
                <Text className="content-card__field-label">{label}</Text>
                <Text className="content-card__field-value">{fmtMeta(key, meta[key])}</Text>
              </View>
            ))}
            {kind === 'meeting' && card.region ? (
              <View className="content-card__field">
                <Text className="content-card__field-label">区域</Text>
                <Text className="content-card__field-value">{regionName || card.region}</Text>
              </View>
            ) : null}
          </View>

          {visualIDs.length > 0 ? <MediaCarousel ids={visualIDs} /> : null}

          {card.summary ? <Text className="content-card__summary">{card.summary}</Text> : null}

          <View className="content-card__tagline">
            {industry.length > 0 ? (
              <View className="content-card__pill">
                <Text className="content-card__pill-label content-card__pill-label--industry">行业：</Text>
                {industry.slice(0, 3).map((t) => (
                  <DictTag key={`ind-${t}`} dimension="industry" code={t} tone="industry" />
                ))}
              </View>
            ) : null}
            {offer.length > 0 ? (
              <View className="content-card__pill">
                <Text className="content-card__pill-label content-card__pill-label--offer">供：</Text>
                {offer.slice(0, 2).map((t) => (
                  <DictTag key={`offer-${t}`} dimension="cooperation_supply" code={t} tone="offer" />
                ))}
              </View>
            ) : null}
            {need.length > 0 ? (
              <View className="content-card__pill">
                <Text className="content-card__pill-label content-card__pill-label--need">需：</Text>
                {need.slice(0, 2).map((t) => (
                  <DictTag key={`need-${t}`} dimension="cooperation_demand" code={t} tone="need" />
                ))}
              </View>
            ) : null}
          </View>

          {isCommerce && card.published_at ? <Text className="content-card__date">{card.published_at}</Text> : null}
        </>
      )}
    </View>
  )
}

function MediaCarousel({ ids }: { ids: string[] }) {
  const [urls, setUrls] = useState<string[]>([])
  const key = ids.join(',')
  useEffect(() => {
    let alive = true
    void mediaURLs(ids.slice(0, 6)).then((list) => {
      if (alive) setUrls(list.filter((u): u is string => Boolean(u)))
    })
    return () => {
      alive = false
    }
  }, [key])
  if (urls.length === 0) return null
  if (urls.length === 1) {
    return <Image className="content-card__cover" src={urls[0]} mode="aspectFill" lazyLoad />
  }
  return (
    <Swiper className="content-card__swiper" circular indicatorDots autoplay={false}>
      {urls.map((u) => (
        <SwiperItem key={u}>
          <Image className="content-card__swiper-img" src={u} mode="aspectFill" lazyLoad />
        </SwiperItem>
      ))}
    </Swiper>
  )
}

function DictTag({ dimension, code, tone }: { dimension: string; code: string; tone: 'need' | 'offer' | 'industry' }) {
  const name = useDictName(dimension, code)
  return <Text className={`content-card__tag content-card__tag--${tone}`}>{name || code}</Text>
}

