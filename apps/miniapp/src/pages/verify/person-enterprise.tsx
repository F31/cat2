import { useEffect, useState } from 'react'
import Taro, { useRouter } from '@tarojs/taro'
import { View, Text, Button, Switch } from '@tarojs/components'
import type { PersonalOrgEntry } from '@catcube/api-client'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import FormField from '../../components/FormField'
import EntityPicker from '../../components/EntityPicker'
import Uploader from '../../components/Uploader'
import StateView from '../../components/StateView'

interface Draft {
  key: string
  id: string
  orgId: string
  orgName: string
  position: string
  materialIds: string[]
  status: number
  rejectReason: string
  persisted: boolean
}

const MAX_ORGS = 10

const statusText = (status: number) =>
  status === 0 ? '审核中' : status === 1 ? '已认证' : status === 2 ? '未通过' : status === 3 ? '未认证' : '待认证'

const newDraft = (unverified: boolean, index = 0): Draft => ({
  key: `new-${Date.now()}-${index}-${Math.random().toString(36).slice(2, 6)}`,
  id: '', orgId: '', orgName: '', position: '', materialIds: [],
  status: unverified ? 3 : -1, rejectReason: '', persisted: false,
})

const toDraft = (e: PersonalOrgEntry): Draft => ({
  key: e.id,
  id: e.id,
  orgId: e.org_id ?? '',
  orgName: e.org_name ?? '',
  position: e.position ?? '',
  materialIds: e.material_file_ids ?? [],
  status: e.status,
  rejectReason: e.reject_reason ?? '',
  persisted: true,
})

// 个人组织认证：唯一写入个人组织信息（组织 + 职务）的入口。
// 支持多条（最多 10 条）：关闭「暂不认证」= 去认证（搜索组织 + 任职证明 + 组织审核）；
// 打开「暂不认证」= 只填组织名称和职位，直接保存为未认证。
export default function PersonalOrgCert() {
  const router = useRouter()
  const focusID = (router.params.id ?? '').trim()
  const fromCard = Boolean(focusID)
  const [entries, setEntries] = useState<Draft[]>([])
  const [unverified, setUnverified] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [saving, setSaving] = useState(false)

  const load = async () => {
    setLoading(true)
    setError(false)
    try {
      await ensureLogin()
      // 从猫平方认证进入：仅用于初次新增，不加载历史认证数据
      if (!fromCard) {
        setEntries([newDraft(false)])
        setUnverified(false)
        setError(false)
        return
      }
      // 从名片页进入：仅加载该条未认证/未通过信息，已认证信息不出现
      const res = await api.personalOrgs()
      const found = (res.items ?? []).find((it) => it.id === focusID)
      if (!found) {
        setEntries([])
        setUnverified(false)
        Taro.showToast({ title: '该组织信息不存在', icon: 'none' })
        return
      }
      setEntries([toDraft(found)])
      setUnverified(found.status === 3)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void Taro.setNavigationBarTitle({ title: '个人组织认证' }).catch(() => undefined)
    void load()
  }, [])

  const setDraft = (key: string, patch: Partial<Draft>) => {
    setEntries((list) => list.map((e) => (e.key === key ? { ...e, ...patch } : e)))
  }

  const addEntry = () => {
    if (entries.length >= MAX_ORGS) {
      Taro.showToast({ title: `最多填写 ${MAX_ORGS} 条组织信息`, icon: 'none' })
      return
    }
    setEntries((list) => [...list, newDraft(unverified, list.length)])
  }

  const removeEntry = (key: string) => {
    setEntries((list) => list.filter((e) => e.key !== key))
  }

  const save = async () => {
    for (let i = 0; i < entries.length; i++) {
      const e = entries[i]
      const locked = e.persisted && (e.status === 0 || e.status === 1)
      if (locked) continue
      if (!e.position.trim()) {
        Taro.showToast({ title: `请填写第 ${i + 1} 条的职位`, icon: 'none' })
        return
      }
      if (unverified) {
        if (!e.orgName.trim()) {
          Taro.showToast({ title: `请填写第 ${i + 1} 条的组织名称`, icon: 'none' })
          return
        }
      } else {
        if (!e.orgId) {
          Taro.showToast({ title: `请搜索并选择第 ${i + 1} 条的组织`, icon: 'none' })
          return
        }
        if (e.materialIds.length === 0) {
          Taro.showToast({ title: `请上传第 ${i + 1} 条的任职证明`, icon: 'none' })
          return
        }
      }
    }
    setSaving(true)
    try {
      const res = await api.savePersonalOrgs({
        certify: !unverified,
        entries: entries.map((e) => ({
          id: e.persisted ? e.id : undefined,
          org_id: unverified ? undefined : e.orgId || undefined,
          org_name: e.orgName.trim() || undefined,
          position: e.position.trim(),
          material_file_ids: unverified ? undefined : e.materialIds,
        })),
      })
      setEntries((res.items ?? []).map(toDraft))
      Taro.showToast({ title: unverified ? '已保存' : '已提交认证，等待组织审核', icon: 'success' })
      setTimeout(() => {
        void Taro.navigateBack().catch(() => Taro.redirectTo({ url: '/pages/verify/index' }).catch(() => undefined))
      }, 600)
    } catch (err) {
      Taro.showToast({ title: err instanceof Error && err.message ? err.message : '保存失败', icon: 'none' })
    } finally {
      setSaving(false)
    }
  }

  return (
    <View className="page">
      <StateView loading={loading} error={error} onRetry={() => void load()} />
      {!loading && !error ? (
        <>
          <View className="detail-block">
            <Text className="detail-block__title">个人组织认证</Text>
            <Text className="detail-block__body">
              {fromCard
                ? '从名片页进入：仅编辑该条未认证/未通过的组织信息，已认证的组织信息不会显示。'
                : '从猫平方认证进入：仅用于初次新增组织信息，不加载历史认证数据。'}
              {'\n'}填写你在组织中的职务。可添加多条（最多 {MAX_ORGS} 条）。已认证由所属组织管理员审核，组织名称与职务会在名片和广场展示。
            </Text>
          </View>

          {unverified ? (
            <View className="detail-block" style={{ background: '#FFFBEB', border: '1px solid #FDE68A' }}>
              <Text className="detail-block__body">
                已打开「暂不认证」：无需搜索组织、无需上传任职证明，只填写组织名称和职位；保存后先以「未认证」展示，之后可随时回来补认证。
              </Text>
            </View>
          ) : null}

          <View className="detail-block">
            <Text className="detail-block__title">组织信息　共 {entries.length} 条</Text>
            {entries.map((e, idx) => {
              const locked = e.persisted && (e.status === 0 || e.status === 1)
              return (
                <View key={e.key} style={{ marginTop: '12px', paddingTop: '12px', borderTop: '1px solid #F3F4F6' }}>
                  <View style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: '8px' }}>
                    <Text style={{ fontSize: '14px', fontWeight: 600, color: locked ? '#2563EB' : '#6B7280' }}>
                      {statusText(e.status)} · 第 {idx + 1} 条
                    </Text>
                    {!locked ? (
                      <Button size="mini" className="btn-secondary" onClick={() => removeEntry(e.key)}>
                        删除
                      </Button>
                    ) : null}
                  </View>
                  {locked ? (
                    <>
                      <FormField label="组织名称" value={e.orgName} readOnly onChange={() => undefined} />
                      <FormField label="职位" value={e.position} readOnly onChange={() => undefined} />
                      {e.status === 0 ? <Text className="form-field__hint">审核中，由该组织管理员审核。</Text> : null}
                    </>
                  ) : unverified ? (
                    <>
                      <FormField
                        label="组织名称"
                        required
                        value={e.orgName}
                        placeholder="填写组织全称"
                        onChange={(v) => setDraft(e.key, { orgName: v })}
                      />
                      <FormField
                        label="职位"
                        required
                        value={e.position}
                        placeholder="如：副总经理 / 业务顾问"
                        onChange={(v) => setDraft(e.key, { position: v })}
                      />
                    </>
                  ) : (
                    <>
                      <EntityPicker
                        kind="org"
                        label="组织名称"
                        required
                        value={e.orgId}
                        valueName={e.orgName}
                        initialKeyword={e.orgName}
                        eligibleOrgOnly
                        onChange={(id, name) => setDraft(e.key, { orgId: id, orgName: name })}
                      />
                      <Text className="form-field__hint">只能选择已入驻并通过企业/机构认证的组织。</Text>
                      <FormField
                        label="职位"
                        required
                        value={e.position}
                        placeholder="如：副总经理 / 业务顾问"
                        onChange={(v) => setDraft(e.key, { position: v })}
                      />
                      <Uploader
                        label="任职证明"
                        required
                        max={3}
                        value={e.materialIds}
                        onChange={(v) => setDraft(e.key, { materialIds: v })}
                      />
                    </>
                  )}
                  {e.status === 2 && e.rejectReason ? (
                    <Text className="form-field__hint">未通过原因：{e.rejectReason}</Text>
                  ) : null}
                </View>
              )
            })}
            {!fromCard ? (
              <Button
                className="btn-secondary"
                style={{ marginTop: '14px' }}
                disabled={entries.length >= MAX_ORGS}
                onClick={addEntry}
              >
                + 添加组织（{entries.length}/{MAX_ORGS}）
              </Button>
            ) : null}
            <Text className="form-field__hint">两种状态都允许多条填写，最多 {MAX_ORGS} 条；编辑名片只调整展示顺序，不改这里的文字。</Text>
          </View>

          <View className="detail-block">
            <View style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
              <View style={{ flex: 1, paddingRight: '12px' }}>
                <Text className="detail-block__title">认证开关 · 暂不认证</Text>
                <Text className="form-field__hint">
                  {unverified
                    ? '已开启：只填写组织名称和职位，保存后为「未认证」。'
                    : '关闭（去认证）：搜索已认证组织并上传任职证明，提交后由组织管理员审核。'}
                </Text>
              </View>
              <Switch checked={unverified} color="#2563EB" onChange={(ev) => setUnverified(ev.detail.value)} />
            </View>
          </View>

          <Button className="btn-primary" loading={saving} onClick={() => void save()}>
            {unverified ? '保存' : '提交认证'}
          </Button>
        </>
      ) : null}
    </View>
  )
}
