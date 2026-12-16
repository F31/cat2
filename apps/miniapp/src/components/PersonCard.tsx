import { View, Text, Image } from '@tarojs/components'
import type { ReactNode } from 'react'
import type { DiscoveryCard } from '@catcube/api-client'
import { useRegionName } from '../hooks/useRegionName'
import { useDictName } from '../hooks/useDictName'
import { useMediaURL } from '../hooks/useMediaURL'
import { simplifyOrgRelationMark, simplifyPersonalCertMark } from '../services/certBadges'

const DEFAULT_AVATAR = require('../assets/default-avatar.png')

interface PersonCardProps {
  card: DiscoveryCard
  showScore?: boolean
  onClick?: (card: DiscoveryCard) => void
}

// 个人/企业名片卡：上区头像+资料；组织与职务全部排在名字下方，
// 之后依次是个人认证信息（组织用户无）、地域、行业、供、需。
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
    ? (card.cert_marks ?? []).filter((m) => m.startsWith('个人认证')).map(simplifyPersonalCertMark)
    : []
  const orgRelationMarks = isOrg
    ? (card.cert_marks ?? []).filter((m) => m.startsWith('组织关系认证')).map((m) => simplifyOrgRelationMark(m, card.title))
    : []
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
            {isOrg ? (
              <Text style={{ marginLeft: '6px', padding: '1px 6px', borderRadius: '999px', fontSize: '11px', color: '#1D4ED8', background: '#DBEAFE', border: '1px solid #BFDBFE' }}>已认证</Text>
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
            <MetaRow icon={<MetaIcon kind="personal" />} label="个人认证">
              <Text style={{ fontSize: '12px', color: '#1D4ED8' }}>
                {personalCertMarks.join(' ｜ ')}
              </Text>
            </MetaRow>
          ) : null}

          {isOrg && orgRelationMarks.length > 0 ? (
            <MetaRow icon={<MetaIcon kind="relation" />} label="组织关系">
              <Text style={{ fontSize: '12px', color: '#374151' }}>{orgRelationMarks.join(' ｜ ')}</Text>
            </MetaRow>
          ) : null}

          {card.region ? (
            <MetaRow icon={<MetaIcon kind="region" />} label="地域">
              <Text style={{ fontSize: '12px', color: '#374151' }}>{regionName || card.region}</Text>
            </MetaRow>
          ) : null}

          {industry.length > 0 ? (
            <MetaRow icon={<MetaIcon kind="industry" />} label="行业">
              {industry.slice(0, 3).map((c) => (
                <DictTag key={`i-${c}`} dimension="industry" code={c} tone="industry" />
              ))}
            </MetaRow>
          ) : null}

          {offer.length > 0 || need.length > 0 ? (
            <View style={{ marginTop: '3px' }}>
              {offer.length > 0 ? (
                <MetaRow icon={<MetaIcon kind="supply" />} label="供" tight>
                  {offer.slice(0, 2).map((c) => (
                    <DictTag key={`o-${c}`} dimension="cooperation_supply" code={c} tone="offer" />
                  ))}
                </MetaRow>
              ) : null}
              {need.length > 0 ? (
                <MetaRow icon={<MetaIcon kind="demand" />} label="需" tight>
                  {need.slice(0, 2).map((c) => (
                    <DictTag key={`n-${c}`} dimension="cooperation_demand" code={c} tone="need" />
                  ))}
                </MetaRow>
              ) : null}
            </View>
          ) : null}

          {card.owner_advantage ? (
            <MetaRow icon={<MetaIcon kind="advantage" />} label="优势">
              <Text style={{ fontSize: '12px', color: '#374151' }}>{card.owner_advantage}</Text>
            </MetaRow>
          ) : null}
          {card.owner_identity ? (
            <MetaRow icon={<MetaIcon kind="identity" />} label="身份">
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

function MetaRow({
  icon, label, children, tight = false,
}: { icon: ReactNode; label: string; children: ReactNode; tight?: boolean }) {
  return (
    <View style={{ display: 'flex', alignItems: 'flex-start', marginTop: tight ? '3px' : '6px' }}>
      <View style={{ width: '20px', height: '20px', flexShrink: 0, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
        {icon}
      </View>
      <View style={{ flex: 1, display: 'flex', flexWrap: 'wrap', alignItems: 'center' }}>
        <Text style={{ fontSize: '12px', color: '#6B7280', marginRight: '4px' }}>{label}：</Text>
        {children}
      </View>
    </View>
  )
}

type MetaIconKind = 'region' | 'industry' | 'supply' | 'demand' | 'personal' | 'relation' | 'advantage' | 'identity'

const META_GLYPHS: Record<Exclude<MetaIconKind, 'region'>, string> = {
  industry: '▦',
  supply: '↑',
  demand: '↓',
  personal: '✓',
  relation: '∞',
  advantage: '★',
  identity: '◆',
}

// 统一风格的小图标：浅蓝渐变圆角底板 + 内阴影；地域使用立体坐标针。
function MetaIcon({ kind }: { kind: MetaIconKind }) {
  if (kind === 'region') {
    return (
      <View style={{ width: '18px', height: '20px', position: 'relative', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
        <View
          style={{
            width: '13px', height: '13px', borderRadius: '7px 7px 7px 2px',
            transform: 'rotate(-45deg)',
            background: 'linear-gradient(135deg, #93C5FD 0%, #2563EB 100%)',
            border: '1px solid rgba(37,99,235,0.35)',
            boxShadow: '0 2px 4px rgba(37,99,235,0.35), inset 1px 1px 2px rgba(255,255,255,0.65)',
          }}
        />
        <View
          style={{
            position: 'absolute', width: '4px', height: '4px', borderRadius: '50%',
            background: '#FFFFFF', top: '6px', left: '6px',
            boxShadow: 'inset 0 0 2px rgba(37,99,235,0.45)',
          }}
        />
      </View>
    )
  }
  return (
    <View
      style={{
        width: '17px', height: '17px', borderRadius: '6px',
        display: 'flex', alignItems: 'center', justifyContent: 'center',
        background: 'linear-gradient(135deg, #F8FAFC 0%, #DCE9F9 100%)',
        border: '1px solid #C7DAF1',
        boxShadow: '0 1px 2px rgba(30,64,175,0.12), inset 0 1px 0 rgba(255,255,255,0.8)',
      }}
    >
      <Text style={{ fontSize: '10px', fontWeight: 700, color: '#3B6EA5', lineHeight: '14px' }}>{META_GLYPHS[kind]}</Text>
    </View>
  )
}

function DictTag({ dimension, code, tone }: { dimension: string; code: string; tone: 'need' | 'offer' | 'industry' }) {
  const name = useDictName(dimension, code)
  return (
    <Text className={`person-card__tag person-card__tag--${tone}`}>{name || code}</Text>
  )
}
