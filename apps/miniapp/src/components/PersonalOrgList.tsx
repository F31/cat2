import { View, Text, Button } from '@tarojs/components'
import type { PersonalOrgEntry } from '@catcube/api-client'

export function personalOrgStatusLabel(status: number): string {
  return status === 0 ? '审核中' : status === 1 ? '已认证' : status === 2 ? '未通过' : status === 3 ? '未认证' : '待认证'
}

// 颜色只跟认证状态走：已认证主色，其余置灰（未认证/审核中/未通过）。
export function personalOrgColor(status: number): string {
  return status === 1 ? '#1D4ED8' : '#9CA3AF'
}

interface Props {
  entries: PersonalOrgEntry[]
  title?: string
  hint?: string
  emptyText?: string
  showStatus?: boolean
  publicView?: boolean
  onReorder?: (from: number, to: number) => void
  /** 详情页：已认证组织点击跳转组织详情 */
  onOrgClick?: (entry: PersonalOrgEntry) => void
  /** 名片编辑：未认证/未通过条目跳转个人组织认证（仅编辑该条） */
  onCertifyEntry?: (entry: PersonalOrgEntry) => void
}

// 个人组织信息展示：认证信息蓝色加标识，未认证信息置灰；编辑名片只排序不改字。
export default function PersonalOrgList({
  entries, title = '组织与职务', hint, emptyText, showStatus = true, publicView = false,
  onReorder, onOrgClick, onCertifyEntry,
}: Props) {
  return (
    <View className="detail-block">
      {title ? <Text className="detail-block__title">{title}</Text> : null}
      {hint ? <Text className="form-field__hint">{hint}</Text> : null}
      {entries.length === 0 ? <Text className="form-field__hint">{emptyText ?? '暂无组织信息'}</Text> : null}
      {entries.map((e, idx) => {
        const verified = e.status === 1
        const color = personalOrgColor(e.status)
        const label = publicView ? (verified ? '已认证' : '未认证') : personalOrgStatusLabel(e.status)
        const canOpenOrg = verified && !!e.org_id && !!onOrgClick
        const canCertify = !!onCertifyEntry && (e.status === 2 || e.status === 3)
        return (
          <View
            key={e.id}
            style={{ display: 'flex', alignItems: 'center', padding: '10px 0', borderBottom: '1px solid #F3F4F6' }}
          >
            <View
              style={{ flex: 1, paddingRight: '8px' }}
              onClick={canOpenOrg ? () => onOrgClick?.(e) : undefined}
            >
              <View style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap' }}>
                <Text style={{ fontSize: '15px', fontWeight: 600, color }}>
                  {e.org_name}
                  {e.position ? ` · ${e.position}` : ''}
                  {canOpenOrg ? ' ›' : ''}
                </Text>
                {showStatus ? (
                  <Text
                    style={{
                      marginLeft: '8px', padding: '1px 8px', borderRadius: '999px', fontSize: '11px',
                      color, background: verified ? '#DBEAFE' : '#F3F4F6',
                    }}
                  >
                    {label}
                  </Text>
                ) : null}
              </View>
              {!publicView && e.status === 2 && e.reject_reason ? (
                <Text style={{ display: 'block', fontSize: '12px', color: '#9CA3AF', marginTop: '2px' }}>
                  未通过原因：{e.reject_reason}
                </Text>
              ) : null}
            </View>
            <View style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
              {canCertify ? (
                <Button size="mini" className="btn-secondary" onClick={() => onCertifyEntry?.(e)}>
                  去认证
                </Button>
              ) : null}
              {onReorder ? (
                <>
                  <Button size="mini" disabled={idx === 0} onClick={() => onReorder(idx, idx - 1)}>
                    ↑
                  </Button>
                  <Button size="mini" disabled={idx === entries.length - 1} onClick={() => onReorder(idx, idx + 1)}>
                    ↓
                  </Button>
                </>
              ) : null}
            </View>
          </View>
        )
      })}
    </View>
  )
}
