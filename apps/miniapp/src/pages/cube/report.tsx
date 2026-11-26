import { fontClass } from '../../services/font'
import { useState } from 'react'
import Taro, { useDidShow, useRouter } from '@tarojs/taro'
import { View, Text, Button, Picker } from '@tarojs/components'
import type { CubeReport } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import StateView from '../../components/StateView'
import FormField from '../../components/FormField'

const STATUS: Record<number, string> = { 0: '待确认', 1: '已确认', 2: '已驳回' }

// 重点客户报备：按状态分组展示；提交（重复仅提示）；猫王/猫蜜确认或驳回（驳回须原因）。
export default function CubeReportPage() {
  const router = useRouter()
  const id = router.params.id ?? ''
  const project = router.params.project ?? ''
  const [projectId, setProjectId] = useState(project)
  const [projects, setProjects] = useState<Array<{ id: string; name: string }>>([])
  const [items, setItems] = useState<CubeReport[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [name, setName] = useState('')
  const [contact, setContact] = useState('')
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [rejecting, setRejecting] = useState<CubeReport | null>(null)
  const [reason, setReason] = useState('')

  const load = async () => {
    setLoading(true)
    setError(false)
    try {
      await ensureLogin()
      const [res, one, two] = await Promise.all([
        api.cubeReports(id, projectId || undefined),
        api.cubeProjects(id, 1).catch(() => ({ items: [] })),
        api.cubeProjects(id, 2).catch(() => ({ items: [] })),
      ])
      setItems(res.items ?? [])
      setProjects(
        [...(one.items ?? []), ...(two.items ?? [])]
          .filter((p, i, arr) => arr.findIndex((x) => x.id === p.id) === i)
          .map((p) => ({ id: p.id, name: p.name })),
      )
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useDidShow(() => {
    void load()
  })

  const submit = async () => {
    if (!name.trim()) {
      Taro.showToast({ title: '请填写客户名称', icon: 'none' })
      return
    }
    try {
      const res = await api.submitCubeReport(id, {
        project_id: projectId || undefined,
        customer_name: name,
        contact_phone: contact,
        amount_wan: Number(amount) || 0,
        note,
      })
      if (res.duplicate) Taro.showToast({ title: '已存在同名报备（仅提示）', icon: 'none' })
      setName(''); setContact(''); setAmount(''); setNote('')
      void load()
    } catch {
      Taro.showToast({ title: '提交失败', icon: 'none' })
    }
  }

  const decide = async (r: CubeReport, approve: boolean, why = '') => {
    try {
      await api.decideCubeReport(id, r.id, approve, why)
      setRejecting(null)
      setReason('')
      void load()
    } catch (e) {
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      Taro.showToast({ title: code === 130011 ? '驳回须填写原因' : '操作失败', icon: 'none' })
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="detail-block">
        <Text className="detail-block__title">重点客户报备流程</Text>
        <Text className="detail-block__body">
          1. 成员提交客户名称、联系人与预计金额{'\n'}
          2. 猫王 / 猫蜜确认归属，避免多人重复跟进{'\n'}
          3. 确认后进入该项目跟进，驳回会显示原因{'\n'}
          4. 同名客户重复提交只提示，不重复占用归属
        </Text>
      </View>
      <View className="detail-block">
        <Text className="detail-block__title">新增报备</Text>
        {projects.length > 0 ? (
          <View className="form-field">
            <View className="form-field__head"><Text className="form-field__label">关联项目</Text></View>
            <Picker
              mode="selector"
              range={['不关联项目', ...projects.map((p) => p.name)]}
              value={projectId ? Math.max(1, projects.findIndex((p) => p.id === projectId) + 1) : 0}
              onChange={(e) => {
                const idx = Number(e.detail.value)
                setProjectId(idx === 0 ? '' : projects[idx - 1]?.id ?? '')
                setTimeout(() => void load(), 0)
              }}
            >
              <View className="org-picker">
                <Text>{projectId ? projects.find((p) => p.id === projectId)?.name || '已选项目' : '不关联项目'}</Text>
                <Text className="org-picker__arrow">›</Text>
              </View>
            </Picker>
          </View>
        ) : null}
        <FormField label="客户名称" required value={name} onChange={setName} />
        <FormField label="联系人手机号" value={contact} onChange={setContact} />
        <FormField label="预计金额（万元）" value={amount} onChange={setAmount} />
        <FormField label="说明（≤200 字）" value={note} onChange={setNote} />
        <Button className="btn-primary" size="mini" onClick={() => void submit()}>
          提交企业确认
        </Button>
      </View>
      <StateView loading={loading} error={error} empty={items.length === 0} emptyText="暂无报备" onRetry={() => void load()}>
        <View className="menu">
          {items.map((r) => (
            <View key={r.id} className="menu__item">
              <View className="menu__row">
                <Text>{r.customer_name} · {STATUS[r.status] ?? r.status}</Text>
              </View>
              {r.reject_reason ? <Text className="form-field__label">驳回原因：{r.reject_reason}</Text> : null}
              {r.status === 0 ? (
                <View className="menu__row-extra">
                  <Text className="row-action" onClick={() => void decide(r, true)}>
                    确认
                  </Text>
                  <Text className="row-action" onClick={() => setRejecting(r)}>
                    驳回
                  </Text>
                </View>
              ) : null}
            </View>
          ))}
        </View>
      </StateView>

      {rejecting ? (
        <View className="auth-mask">
          <View className="auth-modal">
            <Text className="auth-modal__title">驳回报备</Text>
            <Text className="auth-modal__row">客户：{rejecting.customer_name}</Text>
            <FormField label="驳回原因" value={reason} onChange={setReason} />
            <View className="auth-modal__actions">
              <Button className="btn-secondary auth-modal__btn" onClick={() => { setRejecting(null); setReason('') }}>
                取消
              </Button>
              <Button
                className="btn-danger auth-modal__btn"
                onClick={() => {
                  if (!reason.trim()) {
                    Taro.showToast({ title: '请填写原因', icon: 'none' })
                    return
                  }
                  void decide(rejecting, false, reason.trim())
                }}
              >
                确认驳回
              </Button>
            </View>
          </View>
        </View>
      ) : null}
    </View>
  )
}
