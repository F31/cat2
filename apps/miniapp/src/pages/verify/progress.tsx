import { useState } from 'react'
import Taro, { useDidShow, useRouter } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import type { Cert } from '@catcube/api-client'
import { fontClass } from '../../services/font'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'
import { fmtTime } from '../../utils/contentTime'

const LABELS: Record<number, string> = { 1: '实名认证', 2: '个人认证', 3: '个人组织认证', 4: '企业认证', 5: '机构认证', 6: '组织关系认证' }
const FIELD_LABELS: Record<string, string> = {
  real_name: '姓名',
  identity_label: '个人身份 / 标签',
  industry: '所属行业',
  intro: '个人简介',
  position: '企业内职务',
  proof: '任职说明',
  company_name: '企业名称',
  credit_code: '统一社会信用代码',
  legal_person: '法定代表人 / 负责人',
  org_name: '机构名称',
  org_type: '机构类型',
  reg_no: '登记证号 / 批文号',
  contact: '联系人',
  note: '补充说明',
  relation_label: '关系',
  valid_until: '有效期',
  anchor_org_id: '主体组织账号 ID',
}
const STATUS: Record<number, { text: string; tone: string }> = {
  0: { text: '审核中', tone: 'pending' },
  1: { text: '已通过', tone: 'ok' },
  2: { text: '已驳回', tone: 'bad' },
  3: { text: '已撤销', tone: '' },
}

export default function VerifyProgress() {
  const router = useRouter()
  const [certs, setCerts] = useState<Cert[]>([])
  const [realname, setRealname] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)

  const load = async () => {
    setLoading(true)
    setError(false)
    try {
      await ensureLogin()
      const [c, me] = await Promise.all([api.myCerts(), api.me()])
      setCerts(c.items ?? [])
      setRealname(me.realname_status ?? 0)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load()
  })

  // 每种认证的字段骨架：即便历史记录没填，也按类型渲染对应行，
  // 避免"所有类型的详情页长得一模一样"。
  const TYPE_FIELDS: Record<number, string[]> = {
    1: ['real_name'],
    2: ['identity_label', 'industry', 'intro'],
    3: ['position', 'proof'],
    4: ['company_name', 'credit_code', 'legal_person', 'contact'],
    5: ['org_name', 'org_type', 'reg_no', 'legal_person'],
    6: ['relation_label', 'valid_until'],
  }
  const wantType = Number(router.params.type ?? 0) || 0
  const latestByType: Record<number, Cert> = {}
  for (const c of certs) {
    const cur = latestByType[c.cert_type]
    if (!cur || new Date(c.submitted_at).getTime() > new Date(cur.submitted_at).getTime()) {
      latestByType[c.cert_type] = c
    }
  }
  const rows = certs
    .slice()
    .filter((c) => (wantType ? c.cert_type === wantType : true))
    // 同类型已有更新记录时，不再展示旧驳回记录及其驳回原因
    .filter((c) => c.status !== 2 || latestByType[c.cert_type]?.id === c.id)
    .sort((a, b) => a.cert_type - b.cert_type)

  return (
    <View className={`verify-page ${fontClass()}`}>
      <StateView loading={loading} error={error} onRetry={() => void load()}>
        <Text className="verify-section">认证材料与结果</Text>
        {realname === 1 ? <Text className="verify-hint">实名认证已通过</Text> : null}
        {rows.length === 0 ? (
          <View className="verify-empty">
            <Text>暂无认证记录</Text>
            <Button className="btn-primary" onClick={() => Taro.navigateTo({ url: '/pages/verify/index' })}>
              去认证
            </Button>
          </View>
        ) : (
          rows.map((c) => {
            const st = STATUS[c.status] ?? { text: '处理中', tone: '' }
            return (
              <View key={c.id} className="verify-card verify-card--result">
                <View className="verify-card__body">
                  <View className="verify-card__head">
                    <Text className="verify-card__title">{LABELS[c.cert_type] ?? `认证类型 ${c.cert_type}`}</Text>
                    <Text className={`verify-card__status verify-card__status--${st.tone}`}>{st.text}</Text>
                  </View>
                  <Text className="verify-card__desc">提交时间：{fmtTime(c.submitted_at) || '—'}</Text>
                  {c.target_org_name ? (
                    <Text className="verify-card__desc">
                      {c.cert_type === 6 ? '关联组织' : c.cert_type === 3 ? '所属组织' : '目标组织'}：{c.target_org_name}
                    </Text>
                  ) : null}
                  {c.anchor_org_name ? (
                    <Text className="verify-card__desc">主体组织：{c.anchor_org_name}</Text>
                  ) : null}
                  {c.reviewed_at ? <Text className="verify-card__desc">审核时间：{fmtTime(c.reviewed_at)}</Text> : null}
                  {c.status === 2 ? <Text className="verify-card__reason">驳回原因：{c.reject_reason || '材料不完整'}</Text> : null}
                  {/* 按认证类型渲染字段骨架：没有值的行显示"未填写"，不同类型字段集合不同 */}
                  {(TYPE_FIELDS[c.cert_type] ?? Object.keys(c.extra ?? {})).map((k) => {
                    const v = String((c.extra ?? {})[k] ?? '').trim()
                    return (
                      <Text key={k} className="verify-card__desc">
                        {FIELD_LABELS[k] ?? k}：{v || '未填写'}
                      </Text>
                    )
                  })}
                  {c.material_file_ids?.length ? (
                    <Text className="verify-card__desc">
                      认证材料：{c.material_file_ids.length} 份
                    </Text>
                  ) : null}
                </View>
              </View>
            )
          })
        )}
        <Button className="btn-secondary verify-back" onClick={() => Taro.navigateBack()}>
          返回认证中心
        </Button>
      </StateView>
    </View>
  )
}
