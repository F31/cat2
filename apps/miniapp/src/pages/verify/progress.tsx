import { useState } from 'react'
import Taro, { useDidShow } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import type { Cert } from '@catcube/api-client'
import { fontClass } from '../../services/font'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'
import { fmtTime } from '../../utils/contentTime'

const LABELS: Record<number, string> = { 1: '实名认证', 2: '个人认证', 3: '个人组织认证', 4: '企业认证', 5: '机构认证' }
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
}
const STATUS: Record<number, { text: string; tone: string }> = {
  0: { text: '审核中', tone: 'pending' },
  1: { text: '已通过', tone: 'ok' },
  2: { text: '已驳回', tone: 'bad' },
  3: { text: '已撤销', tone: '' },
}

export default function VerifyProgress() {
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

  const rows = certs.slice().sort((a, b) => a.cert_type - b.cert_type)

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
                  {c.reviewed_at ? <Text className="verify-card__desc">审核时间：{fmtTime(c.reviewed_at)}</Text> : null}
                  {c.status === 2 ? <Text className="verify-card__reason">驳回原因：{c.reject_reason || '材料不完整'}</Text> : null}
                  {Object.entries(c.extra ?? {})
                    .filter(([k, v]) => k !== 'ocr_status' && String(v ?? '').trim())
                    .map(([k, v]) => (
                      <Text key={k} className="verify-card__desc">
                        {FIELD_LABELS[k] ?? k}：{String(v)}
                      </Text>
                    ))}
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
