import { View, Text, Button } from '@tarojs/components'
import type { Affiliation, Cert } from '@catcube/api-client'
import { certLabel } from '../../services/certRegistry'

interface Props {
  pending: Affiliation[]
  pendingCerts: Cert[]
  managedLoading: boolean
  onLoadPending: () => void
  onPreviewMaterials: (ids: string[]) => void
  onVerifyAff: (id: string, pass: boolean) => void
  onDecideOrgCert: (id: string, pass: boolean) => void
}

// 组织管理员审核区：独立组件避免认证页同时承担表单、列表和审核流程。
export default function OrgReview({
  pending,
  pendingCerts,
  managedLoading,
  onLoadPending,
  onPreviewMaterials,
  onVerifyAff,
  onDecideOrgCert,
}: Props) {
  return (
    <>
      <View className="detail-block">
        <Text className="detail-block__title">企业 / 机构审核</Text>
        <Text className="detail-block__body">
          已认证企业/机构的管理员，可在此核验归属于本组织的个人用户。
        </Text>
      </View>
      <Button className="btn-secondary" loading={managedLoading} onClick={onLoadPending}>
        查看待核验（{pending.length}）
      </Button>
      {pending.length === 0 ? (
        <Text className="detail-block__body">暂无待核验</Text>
      ) : (
        pending.map((a) => (
          <View key={`focus-v-${String(a.id)}`} className="detail-block">
            <Text className="detail-block__title">
              {a.user_name || `用户 ${a.user_id}`} → {a.org_name || `组织 ${a.org_id}`}
            </Text>
            <Text className="detail-block__body">
              职务：{a.role || '未填写'} · 材料 {a.proof_file_ids?.length ?? 0} 份
            </Text>
            <View className="detail-actions" style={{ marginTop: '16px' }}>
              <Button size="mini" className="btn-primary" onClick={() => onVerifyAff(String(a.id), true)}>
                审核通过
              </Button>
              <Button size="mini" className="btn-secondary" onClick={() => onVerifyAff(String(a.id), false)}>
                拒绝
              </Button>
            </View>
          </View>
        ))
      )}

      {/* 批准加入本组织的个人认证（cert_type=3）/ 组织关系认证（cert_type=6） */}
      <View className="detail-block">
        <Text className="detail-block__title">待我审核的加入申请（{pendingCerts.length}）</Text>
        <Text className="detail-block__body">
          用户申请加入本组织（个人组织认证）或认证与其它组织的关系时，由本组织管理员审核。
        </Text>
      </View>
      {pendingCerts.length === 0 ? (
        <Text className="detail-block__body">暂无待审核的加入申请</Text>
      ) : (
        pendingCerts.map((c) => (
          <View key={`focus-pc-${String(c.id)}`} className="detail-block">
            <Text className="detail-block__title">
              {c.cert_type === 6
                ? '组织申请 · 组织关系认证'
                : c.cert_type === 3
                  ? '个人申请 · 个人组织认证'
                  : certLabel(c.cert_type)}{' '}
              · 认证 #{String(c.id)}
            </Text>
            <Text className="detail-block__body">
              {c.applicant_name || c.extra?.real_name
                ? `申请人：${c.applicant_name || c.extra?.real_name}　`
                : ''}
              {c.extra?.position ? `职务：${c.extra.position}` : ''}
            </Text>
            {c.cert_type === 3 && c.target_org_name ? (
              <Text className="detail-block__body">申请加入：{c.target_org_name}</Text>
            ) : null}
            {c.cert_type === 6 ? (
              <>
                {c.target_org_name ? (
                  <Text className="detail-block__body">关联组织：{c.target_org_name}</Text>
                ) : null}
                {c.anchor_org_name ? (
                  <Text className="detail-block__body">主体组织：{c.anchor_org_name}</Text>
                ) : null}
                <Text className="detail-block__body">
                  关系：{c.extra?.relation_label || '—'}　有效期：{c.extra?.valid_until || '长期'}
                </Text>
              </>
            ) : null}
            <Text className="form-field__label">
              提交于 {c.submitted_at ? c.submitted_at.slice(0, 16).replace('T', ' ') : ''} · 材料{' '}
              {c.material_file_ids?.length ?? 0} 份
            </Text>
            {(c.material_file_ids?.length ?? 0) > 0 ? (
              <Text
                className="detail-block__body"
                style={{ color: '#2f54eb' }}
                onClick={() => onPreviewMaterials(c.material_file_ids ?? [])}
              >
                查看认证材料 ›
              </Text>
            ) : null}
            <View className="detail-actions" style={{ marginTop: '16px' }}>
              <Button size="mini" className="btn-primary" onClick={() => onDecideOrgCert(String(c.id), true)}>
                批准加入
              </Button>
              <Button size="mini" className="btn-secondary" onClick={() => onDecideOrgCert(String(c.id), false)}>
                驳回
              </Button>
            </View>
          </View>
        ))
      )}
    </>
  )
}
