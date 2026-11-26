import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Button,
  Descriptions,
  Drawer,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Steps,
  Table,
  Tag,
  Upload,
  message,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import type { UploadFile, UploadProps } from 'antd/es/upload/interface'
import {
  adminApi,
  type AdminContent,
  type AdminOrg,
  type DictOption,
} from '../api/admin'

const STATUS: Record<number, { text: string; color: string }> = {  0: { text: '审核中', color: 'orange' },
  1: { text: '展示中', color: 'green' },
  2: { text: '已下架', color: 'default' },
}

// 展示中的产品不可直接删除；已下架或已被驳回的产品可删除后进入回收站。
const isDeletable = (r: AdminContent) => r.status !== 1 && (r.status === 2 || Boolean(r.reject_reason))

const FIELD_LABELS: Record<string, string> = {
  category: '产品分类',
  brand: '品牌',
  spec: '规格型号',
  unit_price_text: '单价',
  supply_cycle: '供货周期',
  application_scenario: '应用场景',
  agency_policy: '代理政策',
  carousel_file_ids: '产品图片',
  target_customers: '目标客户',
  target_channels: '目标渠道',
  core_strength: '核心优势',
  key_points: '关键点描述',
  intro: '产品简介',
  contact_phone: '合作联系',
}

type ProductForm = {
  title: string
  category?: string
  brand?: string
  spec?: string
  unit_price_text?: string
  supply_cycle?: string
  application_scenario?: string
  agency_policy?: string
  region_code?: string
  industry_codes?: string[]
  need_codes?: string[]
  offer_codes?: string[]
  target_customers?: string
  target_channels?: string
  core_strength?: string
  key_points?: string
  intro?: string
  contact_phone?: string
}

function errText(e: unknown): string {
  return e instanceof Error ? e.message : '操作失败'
}

function optLabel(options: DictOption[], code?: string): string {
  return options.find((o) => o.code === code)?.label ?? code ?? '—'
}

// 产品库：列表 / 三步入库 / 审核 / 详情。
export default function Products() {
  const [rows, setRows] = useState<AdminContent[]>([])
  const [loading, setLoading] = useState(false)
  const [status, setStatus] = useState<number | undefined>()
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(0)

  const [createOpen, setCreateOpen] = useState(false)
  const [step, setStep] = useState(0)
  const [orgQ, setOrgQ] = useState('')
  const [orgs, setOrgs] = useState<AdminOrg[]>([])
  const [orgId, setOrgId] = useState('')
  const [selectedOrg, setSelectedOrg] = useState<AdminOrg | null>(null)
  const [ownerNames, setOwnerNames] = useState<Record<string, string>>({})
  const [ownerInfo, setOwnerInfo] = useState<Record<string, { name: string; phone: string }>>({})
  const [saving, setSaving] = useState(false)
  const [form] = Form.useForm<ProductForm>()
  const [fileList, setFileList] = useState<UploadFile[]>([])

  const [dicts, setDicts] = useState<Record<string, DictOption[]>>({})
  const [detail, setDetail] = useState<(AdminContent & { fields?: Record<string, unknown> }) | null>(null)
  const [review, setReview] = useState<{ row: AdminContent; approve: boolean } | null>(null)
  const [reason, setReason] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const [batch, setBatch] = useState<{ action: 'approve' | 'takedown' | 'delete' } | null>(null)
  const [batchReason, setBatchReason] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await adminApi.contents({ kind: 'product', status, page, pageSize: 20 })
      const items = res.items ?? []
      setRows(items)
      setTotal(res.total ?? items.length)
      const ids = Array.from(new Set(items.map((r) => r.owner_ref?.id).filter(Boolean) as string[]))
      const brief = ids.length ? await adminApi.usersBrief(ids).catch(() => ({ items: [] })) : { items: [] }
      const byId = new Map(brief.items.map((u) => [u.id, u]))
      const entries = ids.map((id) => {
        const u = byId.get(id)
        return [id, u ? { name: u.real_name || u.nickname || id, phone: u.phone_masked || '未绑定' } : { name: id, phone: '—' }] as const
      })
      setOwnerInfo(Object.fromEntries(entries))
    } catch (e) {
      message.error(errText(e))
    } finally {
      setLoading(false)
    }
  }, [status, page])

  useEffect(() => {
    void adminApi
      .orgs({ limit: 200 })
      .then((r) => {
        const map: Record<string, string> = {}
        for (const o of r.items ?? []) map[o.id] = o.name
        setOwnerNames(map)
      })
      .catch(() => undefined)
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  useEffect(() => {
    void Promise.all(['region', 'industry', 'need', 'offer'].map((d) => adminApi.dictOptions(d)))
      .then(([region, industry, need, offer]) => setDicts({ region, industry, need, offer }))
      .catch(() => undefined)
  }, [])

  useEffect(() => {
    if (!createOpen) return
    const timer = setTimeout(() => {
      void adminApi.orgs({ q: orgQ.trim() || undefined, limit: 30 })
        .then((r) => setOrgs(r.items ?? []))
        .catch(() => undefined)
    }, 250)
    return () => clearTimeout(timer)
  }, [orgQ, createOpen])

  const resetCreate = () => {
    setCreateOpen(false)
    setStep(0)
    setOrgId('')
    setSelectedOrg(null)
    setOrgQ('')
    form.resetFields()
    setFileList([])
  }

  const pickOrg = (id: string) => {
    const org = orgs.find((o) => o.id === id) ?? null
    setOrgId(id)
    setSelectedOrg(org)
    if (org) {
      form.setFieldsValue({
        region_code: org.region_code,
        industry_codes: org.industry_codes ?? [],
      })
    }
  }

  const next = async () => {
    if (step === 0) {
      if (!orgId) {
        message.warning('请先选择企业')
        return
      }
      setStep(1)
      return
    }
    try {
      await form.validateFields()
      if (fileList.length === 0) {
        message.warning('请上传至少 1 张产品图片')
        return
      }
      setStep(2)
    } catch {
      /* 表单错误由 AntD 展示 */
    }
  }

  const customRequest: UploadProps['customRequest'] = async ({ file, onSuccess, onError }) => {
    try {
      const id = await adminApi.uploadAdminMedia(file as File)
      onSuccess?.(id)
    } catch (e) {
      onError?.(e as Error)
    }
  }

  const submit = async () => {
    const v = await form.validateFields()
    setSaving(true)
    try {
      const images = fileList.map((f) => String(f.response ?? '')).filter(Boolean)
      await adminApi.createProduct({
        owner_id: orgId,
        title: v.title,
        region_code: v.region_code,
        industry_codes: v.industry_codes ?? [],
        need_codes: v.need_codes ?? [],
        offer_codes: v.offer_codes ?? [],
        fields: {
          category: v.category,
          brand: v.brand,
          spec: v.spec,
          unit_price_text: v.unit_price_text,
          supply_cycle: v.supply_cycle,
          application_scenario: v.application_scenario,
          agency_policy: v.agency_policy,
          carousel_file_ids: images,
          target_customers: v.target_customers,
          target_channels: v.target_channels,
          core_strength: v.core_strength,
          key_points: v.key_points,
          intro: v.intro,
          contact_phone: v.contact_phone,
        },
      })
      message.success('产品已入库，等待审核')
      resetCreate()
      void load()
    } catch (e) {
      message.error(errText(e))
    } finally {
      setSaving(false)
    }
  }

  const openDetail = async (row: AdminContent) => {
    try {
      setDetail(await adminApi.contentDetail(row.id))
    } catch (e) {
      message.error(errText(e))
    }
  }

  const submitBatch = async () => {
    if (!batch || selected.length === 0) return
    const targets = rows.filter((r) => selected.includes(r.id))
    const usable =
      batch.action === 'approve'
        ? targets.filter((r) => r.status === 0)
        : batch.action === 'takedown'
          ? targets.filter((r) => r.status === 1)
          : targets.filter((r) => isDeletable(r))
    if (usable.length === 0) {
      message.warning(batch.action === 'delete' ? '只有已下架的产品可以删除' : '所选记录状态不支持该操作')
      return
    }
    if (batch.action === 'takedown' && !batchReason.trim()) {
      message.warning('批量下架必须填写原因')
      return
    }
    try {
      const action = batch.action === 'approve' ? 'review' : batch.action === 'takedown' ? 'takedown' : 'trash'
      const res = await adminApi.batchContents(
        usable.map((r) => r.id),
        action,
        batch.action === 'approve',
        batchReason.trim(),
      )
      if (res.failed > 0) {
        const first = res.items.find((x) => !x.ok)
        message.warning(`成功 ${res.succeeded} 个，失败 ${res.failed} 个${first?.error ? `：${first.error}` : ''}`)
      } else {
        message.success(`已批量处理 ${res.succeeded} 个产品`)
      }
      setSelected([])
      setBatch(null)
      setBatchReason('')
      void load()
    } catch (e) {
      message.error(errText(e))
    }
  }


  const submitReview = async () => {
    if (!review) return
    if (!review.approve && !reason.trim()) {
      message.warning('请填写驳回原因')
      return
    }
    try {
      await adminApi.reviewContent(review.row.id, review.approve, reason.trim())
      message.success(review.approve ? '已通过审核' : '已驳回')
      setReview(null)
      setReason('')
      void load()
    } catch (e) {
      message.error(errText(e))
    }
  }

  const columns: ColumnsType<AdminContent> = [
    { title: '产品名称', dataIndex: 'title' },
    {
      title: '企业用户',
      render: (_, r) => {
        const id = r.owner_ref?.id
        if (!id) return '—'
        return r.owner_name || ownerNames[id] || ownerInfo[id]?.name || id
      },
    },
    { title: '区域', dataIndex: 'region_code', render: (v?: string) => optLabel(dicts.region ?? [], v) },
    {
      title: '状态',
      dataIndex: 'status',
      render: (s: number) => <Tag color={STATUS[s]?.color}>{STATUS[s]?.text ?? s}</Tag>,
    },
    {
      title: '操作',
      render: (_, r) => (
        <Space>
          <Button size="small" onClick={() => void openDetail(r)}>详情</Button>
          {r.status === 0 ? (
            <>
              <Button
                size="small"
                type="primary"
                onClick={() => {
                  setReason('')
                  setReview({ row: r, approve: true })
                }}
              >
                审核
              </Button>
              <Button
                size="small"
                danger
                onClick={() => {
                  setReason('')
                  setReview({ row: r, approve: false })
                }}
              >
                驳回
              </Button>
            </>
          ) : null}
        </Space>
      ),
    },
  ]

  const orgOptions = useMemo(
    () => orgs.map((o) => ({ value: o.id, label: `${o.name}（${o.region_code || '未设置区域'}）` })),
    [orgs],
  )
  const selectedRows = rows.filter((r) => selected.includes(r.id))

  return (
    <>
      <Space style={{ marginBottom: 16 }}>
        <Select
          allowClear
          placeholder="状态"
          style={{ width: 160 }}
          value={status}
          onChange={(v) => { setStatus(v); setPage(1) }}
          options={[
            { value: 0, label: '审核中' },
            { value: 1, label: '展示中' },
            { value: 2, label: '已下架' },
          ]}
        />
        <Button type="primary" onClick={() => setCreateOpen(true)}>添加产品</Button>
        <Button onClick={() => void load()}>刷新</Button>
        <Button type="primary" disabled={!selectedRows.some((r) => r.status === 0)} onClick={() => setBatch({ action: 'approve' })}>
          批量通过{selected.length > 0 ? `（${selected.length}）` : ''}
        </Button>
        <Button disabled={!selectedRows.some((r) => r.status === 1)} onClick={() => setBatch({ action: 'takedown' })}>
          批量下架{selectedRows.filter((r) => r.status === 1).length > 0 ? `（${selectedRows.filter((r) => r.status === 1).length}）` : ''}
        </Button>
        <Button danger disabled={selectedRows.length === 0 || !selectedRows.every((r) => isDeletable(r))} onClick={() => setBatch({ action: 'delete' })}>
          批量删除{selectedRows.filter((r) => isDeletable(r)).length > 0 ? `（${selectedRows.filter((r) => isDeletable(r)).length}）` : ''}
        </Button>
      </Space>

      <Table
        rowKey="id"
        loading={loading}
        columns={columns}
        dataSource={rows}
        size="small"
        pagination={{ current: page, pageSize: 20, total, showSizeChanger: false, onChange: setPage, showTotal: (n) => `共 ${n} 个` }}
        rowSelection={{ selectedRowKeys: selected, onChange: (keys) => setSelected(keys.map(String)) }}
      />

      <Modal
        title="产品入库"
        width={860}
        open={createOpen}
        onCancel={resetCreate}
        footer={null}
        destroyOnClose
      >
        <Steps current={step} size="small" style={{ marginBottom: 24 }} items={[
          { title: '企业信息' },
          { title: '产品信息' },
          { title: '完成' },
        ]} />
        {step === 0 ? (
          <Space direction="vertical" style={{ width: '100%' }} size="middle">
            <Select
              showSearch
              filterOption={false}
              placeholder="搜索并选择企业"
              style={{ width: '100%' }}
              value={orgId || undefined}
              onSearch={setOrgQ}
              onChange={pickOrg}
              options={orgOptions}
            />
            {selectedOrg ? (
              <Descriptions size="small" column={2} bordered>
                <Descriptions.Item label="企业名称">{selectedOrg.name}</Descriptions.Item>
                <Descriptions.Item label="区域">{selectedOrg.region_code || '—'}</Descriptions.Item>
                <Descriptions.Item label="账号 ID">{selectedOrg.id}</Descriptions.Item>
                <Descriptions.Item label="认证状态">{selectedOrg.realname_status === 1 ? '已实名' : '未实名'}</Descriptions.Item>
              </Descriptions>
            ) : null}
          </Space>
        ) : null}

        <div style={{ display: step === 1 ? 'block' : 'none' }}>
          <Form form={form} layout="vertical">
            <Form.Item name="title" label="产品名称" rules={[{ required: true, message: '请输入产品名称' }, { max: 50 }]}>
              <Input />
            </Form.Item>
            <Form.Item name="category" label="产品分类" rules={[{ required: true, message: '请选择产品分类' }]}>
              <Select
                options={['智能装备', '工业软件', '硬件终端', '耗材配件', '服务方案', '其他'].map((v) => ({ value: v, label: v }))}
              />
            </Form.Item>
            <Form.Item name="brand" label="品牌">
              <Input />
            </Form.Item>
            <Form.Item name="spec" label="规格型号">
              <Input />
            </Form.Item>
            <Form.Item name="unit_price_text" label="单价">
              <Input placeholder="例如：1,280 元/台" />
            </Form.Item>
            <Form.Item name="supply_cycle" label="供货周期">
              <Input placeholder="例如：7 天" />
            </Form.Item>
            <Form.Item name="region_code" label="区域">
              <Select
                showSearch
                allowClear
                optionFilterProp="label"
                options={(dicts.region ?? []).map((o) => ({ value: o.code, label: o.label }))}
              />
            </Form.Item>
            <Form.Item name="industry_codes" label="产品领域标签">
              <Select mode="multiple" optionFilterProp="label" options={(dicts.industry ?? []).map((o) => ({ value: o.code, label: o.label }))} />
            </Form.Item>
            <Form.Item name="need_codes" label="合作需求">
              <Select mode="multiple" optionFilterProp="label" options={(dicts.need ?? []).map((o) => ({ value: o.code, label: o.label }))} />
            </Form.Item>
            <Form.Item name="offer_codes" label="合作提供">
              <Select mode="multiple" optionFilterProp="label" options={(dicts.offer ?? []).map((o) => ({ value: o.code, label: o.label }))} />
            </Form.Item>
            <Form.Item name="target_customers" label="目标客户">
              <Input placeholder="例如：政府、央国企、金融" />
            </Form.Item>
            <Form.Item name="target_channels" label="目标渠道">
              <Input placeholder="例如：代理渠道、城市总代理" />
            </Form.Item>
            <Form.Item name="core_strength" label="产品核心优势" rules={[{ required: true, message: '请填写核心优势' }]}>
              <Input.TextArea rows={2} maxLength={500} showCount />
            </Form.Item>
            <Form.Item name="application_scenario" label="应用场景">
              <Input.TextArea rows={2} maxLength={2000} showCount />
            </Form.Item>
            <Form.Item name="agency_policy" label="代理政策">
              <Input.TextArea rows={2} maxLength={2000} showCount />
            </Form.Item>
            <Form.Item name="key_points" label="产品关键点描述">
              <Input.TextArea rows={2} maxLength={500} showCount />
            </Form.Item>
            <Form.Item name="intro" label="产品简介">
              <Input.TextArea rows={3} maxLength={2000} showCount />
            </Form.Item>
            <Form.Item name="contact_phone" label="合作联系">
              <Input placeholder="手机号（会员可见）" />
            </Form.Item>
            <Form.Item label="产品图片（轮播，至少 1 张）" required>
              <Upload
                listType="picture-card"
                fileList={fileList}
                maxCount={8}
                customRequest={customRequest}
                onChange={({ fileList: fl }) => setFileList(fl)}
              >
                {fileList.length >= 8 ? null : <div>上传</div>}
              </Upload>
            </Form.Item>
          </Form>
        </div>

        {step === 2 ? (
          <Descriptions bordered size="small" column={1}>
            <Descriptions.Item label="企业">{selectedOrg?.name ?? orgId}</Descriptions.Item>
            <Descriptions.Item label="产品名称">{form.getFieldValue('title')}</Descriptions.Item>
            <Descriptions.Item label="区域">{optLabel(dicts.region ?? [], form.getFieldValue('region_code'))}</Descriptions.Item>
            <Descriptions.Item label="图片">{fileList.length} 张</Descriptions.Item>
            <Descriptions.Item label="提交后">进入「审核中」，通过后展示</Descriptions.Item>
          </Descriptions>
        ) : null}

        <Space style={{ marginTop: 24 }}>
          {step > 0 ? <Button onClick={() => setStep(step - 1)}>上一步</Button> : null}
          {step < 2 ? (
            <Button type="primary" onClick={() => void next()}>下一步</Button>
          ) : (
            <Button type="primary" loading={saving} onClick={() => void submit()}>提交入库</Button>
          )}
        </Space>
      </Modal>

      <Modal
        title={review?.approve ? '通过产品审核' : '驳回产品'}
        open={!!review}
        onCancel={() => setReview(null)}
        onOk={() => void submitReview()}
        okText="确认"
        okButtonProps={{ danger: !review?.approve }}
      >
        <p>{review?.row.title}</p>
        <Input.TextArea
          rows={3}
          placeholder={review?.approve ? '备注（可选）' : '驳回原因（必填）'}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
      </Modal>

      <Modal
        title={
          batch?.action === 'approve'
            ? `批量通过（${selected.length}）`
            : batch?.action === 'takedown'
              ? `批量下架（${selectedRows.filter((r) => r.status === 1).length}）`
              : `批量删除（${selectedRows.filter((r) => isDeletable(r)).length}）`
        }
        open={!!batch}
        onOk={() => void submitBatch()}
        onCancel={() => {
          setBatch(null)
          setBatchReason('')
        }}
        okText="确认"
        okButtonProps={{ danger: batch?.action !== 'approve' }}
      >
        {batch?.action === 'approve' ? (
          <Input.TextArea
            rows={3}
            placeholder="批量通过备注（可选）"
            value={batchReason}
            onChange={(e) => setBatchReason(e.target.value)}
          />
        ) : batch?.action === 'takedown' ? (
          <Input.TextArea
            rows={3}
            placeholder="批量下架原因（必填）"
            value={batchReason}
            onChange={(e) => setBatchReason(e.target.value)}
          />
        ) : (
          <p style={{ color: '#888' }}>仅已下架或已驳回产品可删除。删除后进入回收站，确定删除选中的产品？</p>
        )}
      </Modal>

      <Drawer title="产品详情" width={560} open={!!detail} onClose={() => setDetail(null)}>
        {detail ? (
          <Descriptions column={1} bordered size="small">
            <Descriptions.Item label="产品名称">{detail.title}</Descriptions.Item>
            <Descriptions.Item label="企业用户">
              {detail.owner_ref?.id
                ? detail.owner_name || ownerNames[detail.owner_ref.id] ||
                  (ownerInfo[detail.owner_ref.id]
                    ? `${ownerInfo[detail.owner_ref.id].name}（${ownerInfo[detail.owner_ref.id].phone}）`
                    : detail.owner_ref.id)
                : '—'}
            </Descriptions.Item>
            <Descriptions.Item label="状态">
              <Tag color={STATUS[detail.status]?.color}>{STATUS[detail.status]?.text ?? detail.status}</Tag>
            </Descriptions.Item>
            <Descriptions.Item label="区域">{optLabel(dicts.region ?? [], detail.region_code)}</Descriptions.Item>
            {Object.entries(detail.fields ?? {}).map(([k, v]) => (
              <Descriptions.Item key={k} label={FIELD_LABELS[k] ?? k}>
                {Array.isArray(v) ? v.join('、') : String(v ?? '—')}
              </Descriptions.Item>
            ))}
            {detail.reject_reason ? (
              <Descriptions.Item label="驳回原因">{detail.reject_reason}</Descriptions.Item>
            ) : null}
          </Descriptions>
        ) : null}
      </Drawer>
    </>
  )
}
