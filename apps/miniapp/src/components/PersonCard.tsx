import { View, Text, Image } from '@tarojs/components'
import type { ReactNode } from 'react'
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

// 个人/企业名片卡：上区头像+资料；组织与职务全部排在名字下方，
// 之后依次是个人认证信息（组织用户无）、地域、行业、供需。
export default function PersonCard({ card, showScore: forceScore, onClick }: PersonCardProps) {
  const isOrg = card.type === 'org'
  const avatarURL = useMediaURL(typeof card.avatar === 'string' ? card.avatar : '')
  const regionName = useRegionName(card.region)
  const score = Number(card.score) || 0
  const showScore = forceScore || score > 0

  const rawSub = String(card.owner_sub || '')
  const [company, jobTitle] = rawSub.split('·').map((s) => s.trim())
  const level = Number(card.member_level) || 0
  const ownerOrgs = Array.isArray(card.owner_orgs) ? card.owner_orgs : []
  const industry = Array.isArray(card.industry) ? card.industry : []
  const offer = Array.isArray(card.offer) ? card.offer : []
  const need = Array.isArray(card.need) ? card.need : []
  const personalCertMarks = !isOrg
    ? (card.cert_marks ?? []).filter((m) => m.startsWith('个人认证'))
    : []
  const orgCertLabels = isOrg ? (card.cert_labels ?? []) : []
  const orgCertMarks = isOrg ? (card.cert_marks ?? []) : []
  const fallbackCompany = company || (isOrg ? card.owner_sub || '' : '')

  return (
    <View className="person-card" onClick={() => onClick?.(card)}>
      <View className="person-card__top">
        <View className="person-card__avatar">
          <Image className="person-card__avatar-img" src={avatarURL || DEFAULT_AVATAR} mode="aspectFill" />
        </View>
        <View className="person-card__body">
          <View className="person-card__name-row">
            <Text className="person-card__name">{card.title || '未命名'}</Text>
            {card.realname && !isOrg ? (
              <Text style={{ fontSize: '11px', color: '#9CA3AF', marginLeft: '6px' }}>已实名</Text>
            ) : null}
            {level > 0 ? <Text className="person-card__member">{isOrg ? '会员企业' : 'VIP'}</Text> : null}
          </View>

          {ownerOrgs.length > 0 ? (
            ownerOrgs.map((o, idx) => {
              const color = o.verified ? '#1D4ED8' : '#9CA3AF'
              return (
                <View key={`org-${o.id ?? o.org_name}`} style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', marginTop: idx === 0 ? '4px' : '2px' }}>
                  <Text style={{ fontSize: idx === 0 ? '13px' : '12px', fontWeight: idx === 0 ? 600 : 400, color }}>
                    {o.org_name}
                    {o.position ? ` · ${o.position}` : ''}
                  </Text>
                  <Text
                    style={{
                      marginLeft: '6px', padding: '1px 6px', borderRadius: '999px', fontSize: '11px',
                      color, background: o.verified ? '#DBEAFE' : '#F3F4F6',
                    }}
                  >
                    {o.verified ? '已认证' : '未认证'}
                  </Text>
                </View>
              )
            })
          ) : fallbackCompany ? (
            <View className="person-card__name-row">
              <Text className="person-card__company">{fallbackCompany}</Text>
              {jobTitle ? <Text className="person-card__job">{jobTitle}</Text> : null}
            </View>
          ) : null}

          {personalCertMarks.length > 0 ? (
            <MetaRow icon="✦" label="个人认证">
              <Text style={{ fontSize: '12px', color: '#1D4ED8' }}>
                {personalCertMarks.map((m) => m.replace(/^个人认证：/, '')).join(' ｜ ')}
              </Text>
            </MetaRow>
          ) : null}

          {isOrg && orgCertLabels.length > 0 ? (
            <MetaRow icon="✦" label="认证">
              <View style={{ display: 'flex', flexWrap: 'wrap' }}>
                {orgCertLabels.slice(0, 4).map((l) => (
                  <Text key={`cert-${l}`} className="person-card__member person-card__cert" style={{ marginRight: '4px' }}>
                    {l}
                  </Text>
                ))}
              </View>
            </MetaRow>
          ) : null}
          {isOrg && orgCertMarks.length > 0 ? (
            <MetaRow icon="✓" label="认证信息">
              <Text style={{ fontSize: '12px', color: '#6B7280' }}>{orgCertMarks.join(' ｜ ')}</Text>
            </MetaRow>
          ) : null}

          {card.region ? (
            <MetaRow icon="◎" label="地域">
              <Text style={{ fontSize: '12px', color: '#374151' }}>{regionName || card.region}</Text>
            </MetaRow>
          ) : null}

          {industry.length > 0 ? (
            <MetaRow icon="▦" label="行业">
              {industry.slice(0, 3).map((c) => (
                <DictTag key={`i-${c}`} dimension="industry" code={c} tone="industry" />
              ))}
            </MetaRow>
          ) : null}

          {offer.length > 0 || need.length > 0 ? (
            <MetaRow icon="⇄" label="供需">
              {offer.length > 0 ? (
                <>
                  <Text className="person-card__prefix person-card__prefix--offer">供：</Text>
                  {offer.slice(0, 2).map((c) => (
                    <DictTag key={`o-${c}`} dimension="cooperation_supply" code={c} tone="offer" />
                  ))}
                </>
              ) : null}
              {need.length > 0 ? (
                <>
                  <Text className="person-card__prefix person-card__prefix--need">需：</Text>
                  {need.slice(0, 2).map((c) => (
                    <DictTag key={`n-${c}`} dimension="cooperation_demand" code={c} tone="need" />
                  ))}
                </>
              ) : null}
            </MetaRow>
          ) : null}

          {card.owner_advantage ? (
            <MetaRow icon="◇" label="优势">
              <Text style={{ fontSize: '12px', color: '#374151' }}>{card.owner_advantage}</Text>
            </MetaRow>
          ) : null}
          {card.owner_identity ? (
            <MetaRow icon="◆" label="身份">
              <Text style={{ fontSize: '12px', color: '#374151' }}>{card.owner_identity}</Text>
            </MetaRow>
          ) : null}
        </View>
        {showScore ? (
          <View className="person-card__score">
            <Text className="person-card__score-num">{Math.round(score)}</Text>
            <Text className="person-card__score-label">匹配度</Text>
          </View>
        ) : null}
      </View>
    </View>
  )
}

function MetaRow({ icon, label, children }: { icon: string; label: string; children: ReactNode }) {
  return (
    <View style={{ display: 'flex', alignItems: 'flex-start', marginTop: '6px' }}>
      <Text style={{ width: '18px', flexShrink: 0, fontSize: '12px', color: '#6B7280', lineHeight: '20px' }}>{icon}</Text>
      <View style={{ flex: 1, display: 'flex', flexWrap: 'wrap', alignItems: 'center' }}>
        <Text style={{ fontSize: '12px', color: '#6B7280', marginRight: '4px' }}>{label}：</Text>
        {children}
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
