import { useEffect, useState } from 'react'
import { Button, Descriptions, Image, Input, Modal, Select, Space, Spin, Table, Tag, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { adminApi, type AdminContent } from '../api/admin'
import { useServerTable } from '../hooks/useServerTable'
import { useOwnerBriefs } from '../hooks/useOwnerBriefs'

const STATUS: Record<number, { text: string; color: string }> = {  0: { text: '审核中', color: 'orange' },
  1: { text: '展示中', color: 'green' },
  2: { text: '已下架', color: 'default' },
}

const KIND_LABEL: Record<string, string> = {
  project: '项目',
  product: '产品',
  meeting: '会议',
  event: '活动',
  'content.project': '项目',
  'content.product': '产品',
  'content.meeting': '会议',
  'content.event': '活动',
}
const kindText = (kind?: string) => (kind ? KIND_LABEL[kind] ?? kind : '—')

function errText(e: unknown): string {
  return e instanceof Error ? e.message : '操作失败'
}

const FIELD_LABELS: Record<string, string> = {
  project_type: '项目类型',
  cooperation_mode: '合作模式',
  budget_text: '预算',
  demander: '需求方',
  undertaker: '承接方',
  image_file_ids: '项目图片',
  cooperation_demand: '合作需求',
  amount_wan: '金额（万）',
  stage: '阶段',
  category: '产品分类',
  brand: '品牌',
  spec: '规格型号',
  unit_price_text: '单价',
  supply_cycle: '供货周期',
  application_scenario: '应用场景',
  agency_policy: '代理政策',
  carousel_file_ids: '产品图片',
  theme: '会议主题',
  host: '主办方',
  cover_file_id: '会议封面',
  poster_file_id: '活动海报',
  event_type: '活动类型',
  start_at: '开始时间',
  end_at: '结束时间',
  location: '地点',
  signup_required: '需要报名',
  attendee_target: '参会对象',
  agenda: '议程',
  ticketing_plan: '票务方案',
  target_customers: '目标客户',
  target_channels: '目标渠道',
  core_strength: '核心优势',
  key_points: '关键点',
  intro: '简介',
  contact_phone: '合作联系',
}

function fieldLabel(k: string): string {
  return FIELD_LABELS[k] ?? k
}

function isMediaField(k: string): boolean {
  return k.endsWith('_file_id') || k.endsWith('_file_ids')
}

function MediaValue({ ids }: { ids: string[] }) {
  const [urls, setUrls] = useState<string[]>([])
  useEffect(() => {
    let alive = true
    void Promise.all(ids.map((id) => adminApi.adminMediaObjectURL(id).catch(() => ''))).then((list) => {
      if (alive) setUrls(list.filter(Boolean))
    })
    return () => {
      alive = false
    }
  }, [ids.join(',')])
  if (urls.length === 0) return <span>{ids.join(', ') || '—'}</span>
  return (
    <Space wrap>
      {urls.map((u) => (
        <Image key={u} src={u} width={96} height={96} style={{ objectFit: 'cover', borderRadius: 6 }} />
      ))}
    </Space>
  )
}

function mediaIDs(v: unknown): string[] {
  const raw = Array.isArray(v) ? v : v ? [v] : []
  return raw.map((x) => String(x)).filter((x) => /^\d+$/.test(x))
}

function statusText(r: AdminContent): string {
  if (r.status === 0 && r.pending_action === 'delete') return '删除待审核'
  if (r.status === 0 && r.pending_action === 'revision') return '修改待审核'
  if (r.status === 2 && r.pending_action === 'restore') return '恢复待审核'
  return STATUS[r.status]?.text ?? String(r.status)
}

const isDeletable = (r: AdminContent) => r.status !== 1 && (r.status === 2 || Boolean(r.reject_reason))
const fmtTime = (v?: string) => (v ? new Date(v).toLocaleString('zh-CN', { hour12: false }) : '—')
const fmtDateTime = (v: unknown) => {
  if (!v) return '—'
  const d = new Date(String(v))
  if (Number.isNaN(d.getTime())) return String(v)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

// 内容管理：列表 + 下架（下架原因）。
export default function Contents() {
  const [kind, setKind] = useState<string | undefined>()
  const [status, setStatus] = useState<number | undefined>()
  const [trashed, setTrashed] = useState(false)
  const [page, setPage] = useState(1)
  const [target, setTarget] = useState<AdminContent | null>(null)
  const [reason, setReason] = useState('')
  const [review, setReview] = useState<{ row: AdminContent; approve: boolean } | null>(null)
  const [reviewReason, setReviewReason] = useState('')
  const [detail, setDetail] = useState<(AdminContent & { fields?: Record<string, unknown> }) | null>(null)
  const [previous, setPrevious] = useState<{ title?: string; summary?: string; region_code?: string; fields?: Record<string, unknown> } | null>(null)
  const [signups, setSignups] = useState<Array<{ user_id: string; nickname?: string; signed_up_at: string }>>([])
  const [detailLoading, setDetailLoading] = useState(false)
  const [regions, setRegions] = useState<Array<{ code: string; label: string }>>([])
  const [selected, setSelected] = useState<string[]>([])
  const [batch, setBatch] = useState<{ action: 'approve' | 'takedown' | 'delete' } | null>(null)
  const [batchReason, setBatchReason] = useState('')

  const { rows, loading, total, reload } = useServerTable<AdminContent>(async () => {
    const res = await adminApi.contents({ kind, status, trashed, page, pageSize: 20 })
    const items = res.items ?? []
    return { items, total: res.total ?? items.length }
  }, [kind, status, trashed, page])
  // 归属人摘要独立拉取（不阻塞列表；旧请求 abort 后不再写状态）
  const ownerMap = useOwnerBriefs(rows.map((r) => r.owner_ref?.id))

  useEffect(() => {
    void adminApi
      .dictOptions('region')
      .then((items) => setRegions((items ?? []).map((o) => ({ code: o.code, label: o.label }))))
      .catch(() => undefined)
  }, [])

  const confirmTakedown = async () => {
    if (!target) return
    try {
      await adminApi.takedownContent(target.id, reason)
      message.success('已下架')
      setTarget(null)
      void reload()
    } catch (e) {
      message.error(errText(e))
    }
  }

  const confirmReview = async () => {
    if (!review) return
    if (!review.approve && !reviewReason.trim()) {
      message.warning('驳回需填写原因')
      return
    }
    try {
      await adminApi.reviewContent(review.row.id, review.approve, reviewReason)
      message.success('已处理')
      setReview(null)
      setReviewReason('')
      void reload()
    } catch (e) {
      message.error(errText(e))
    }
  }

  const selectedRows = rows.filter((r) => selected.includes(r.id))

  const submitBatch = async () => {
    if (!batch || selectedRows.length === 0) return
    const usable =
      batch.action === 'approve'
        ? selectedRows.filter((r) => r.status === 0)
        : batch.action === 'takedown'
          ? selectedRows.filter((r) => r.status === 1)
          : selectedRows.filter((r) => isDeletable(r))
    if (usable.length === 0) {
      message.warning(batch.action === 'delete' ? '只有已驳回或已下架的内容可以删除' : '所选记录状态不支持该操作')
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
        message.warning(`成功 ${res.succeeded} 条，失败 ${res.failed} 条${first?.error ? `：${first.error}` : ''}`)
      } else {
        message.success(`已批量处理 ${res.succeeded} 条`)
      }
      setSelected([])
      setBatch(null)
      setBatchReason('')
      void reload()
    } catch (e) {
      message.error(errText(e))
    }
  }

  const openDetail = async (row: AdminContent) => {
    setDetailLoading(true)
    try {
      const [d, p] = await Promise.all([
        adminApi.contentDetail(row.id),
        adminApi.contentPrevious(row.id).catch(() => null),
      ])
      setDetail(d)
      setPrevious(p)
      if (d.kind === 'event' || d.kind === 'meeting') {
        const s = await adminApi.contentSignups(row.id).catch(() => ({ items: [] }))
        setSignups(s.items ?? [])
      } else {
        setSignups([])
      }
    } catch (e) {
      message.error(errText(e))
    } finally {
      setDetailLoading(false)
    }
  }

  const formatValue = (v: unknown) => {
    if (v === null || v === undefined || v === '') return '—'
    if (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean') return String(v)
    return JSON.stringify(v)
  }

  const columns: ColumnsType<AdminContent> = [
    { title: 'ID', dataIndex: 'id' },
    { title: '类型', dataIndex: 'kind', render: (v: string) => kindText(v) },
    {
      title: '标题',
      dataIndex: 'title',
      render: (t: string, r) => (
        <a onClick={() => void openDetail(r)} style={{ cursor: 'pointer' }}>
          {t || '（无标题）'}
        </a>
      ),
    },
    {
      title: '创建时间',
      dataIndex: 'created_at',
      width: 170,
      render: (v?: string) => fmtTime(v),
    },
    {
      title: '创建用户',
      width: 200,
      render: (_, r) => {
        const id = r.owner_ref?.id
        if (!id) return '—'
        const u = ownerMap[id]
        if (r.owner_name) return `${r.owner_name}${r.owner_phone ? `（${r.owner_phone}）` : ''}`
        return u ? `${u.name}（${u.phone}）` : id
      },
    },
    {
      title: '状态',
      dataIndex: 'status',
      render: (s: number, r) => (
        <Tag color={STATUS[s]?.color}>{statusText(r)}</Tag>
      ),
    },
    { title: '驳回/下架原因', dataIndex: 'reject_reason' },
    {
      title: '操作',
      render: (_, r) => {
        if (trashed) {
          return (
            <Space>
              <Button
                size="small"
                onClick={async () => {
                  await adminApi.undeleteContent(r.id)
                  message.success('已恢复')
                  void reload()
                }}
              >
                恢复
              </Button>
              <Button
                size="small"
                danger
                onClick={() => {
                  Modal.confirm({
                    title: '彻底删除',
                    content: `确认永久删除「${r.title}」？此操作不可恢复。`,
                    okText: '彻底删除',
                    okButtonProps: { danger: true },
                    onOk: async () => {
                      await adminApi.purgeContent(r.id)
                      message.success('已彻底删除')
                      void reload()
                    },
                  })
                }}
              >
                彻底删除
              </Button>
            </Space>
          )
        }
        if (r.status === 0) {
          return (
            <Space>
              <Button
                size="small"
                type="primary"
                onClick={() => {
                  setReview({ row: r, approve: true })
                  setReviewReason('')
                }}
              >
                {r.pending_action === 'delete' ? '通过删除' : '通过'}
              </Button>
              <Button
                size="small"
                danger
                onClick={() => {
                  setReview({ row: r, approve: false })
                  setReviewReason('')
                }}
              >
                驳回
              </Button>
            </Space>
          )
        }
        if (r.status === 1) {
          return (
            <Button
              size="small"
              danger
              onClick={() => {
                setTarget(r)
                setReason('')
              }}
            >
              下架
            </Button>
          )
        }
        if (r.status === 2 && r.pending_action === 'restore') {
          return (
            <Space>
              <Button
                size="small"
                type="primary"
                onClick={async () => {
                  try {
                    await adminApi.restoreContent(r.id, '后台审核恢复上架')
                    message.success('已通过恢复')
                    void reload()
                  } catch (e) {
                    message.error(e instanceof Error ? e.message : '恢复失败')
                  }
                }}
              >
                通过恢复
              </Button>
              <Button
                size="small"
                danger
                onClick={async () => {
                  await adminApi.rejectRestore(r.id)
                  message.success('已驳回恢复')
                  void reload()
                }}
              >
                驳回恢复
              </Button>
            </Space>
          )
        }
        if (r.status === 2) {
          return (
            <Space>
              <Button
                size="small"
                type="primary"
                onClick={async () => {
                  try {
                    await adminApi.restoreContent(r.id, '后台直接恢复上架')
                    message.success('已恢复上架')
                    void reload()
                  } catch (e) {
                    message.error(e instanceof Error ? e.message : '恢复失败')
                  }
                }}
              >
                恢复上架
              </Button>
              <Button
                size="small"
                onClick={async () => {
                  await adminApi.requestRestore(r.id)
                  message.success('已提交恢复申请')
                  void reload()
                }}
              >
                申请恢复
              </Button>
              <Button
                size="small"
                danger
                onClick={() => {
                  Modal.confirm({
                    title: '移入回收站',
                    content: `确认将「${r.title}」移入回收站？可在回收站恢复或彻底删除。`,
                    okText: '移入回收站',
                    okButtonProps: { danger: true },
                    onOk: async () => {
                      await adminApi.deleteContent(r.id)
                      message.success('已移入回收站')
                      void reload()
                    },
                  })
                }}
              >
                移入回收站
              </Button>
            </Space>
          )
        }
        return null
      },
    },
  ]

  return (
    <>
      <Space style={{ marginBottom: 16 }}>
        <Select
          allowClear
          placeholder="类型"
          style={{ width: 160 }}
          value={kind}
          onChange={(v) => { setKind(v); setPage(1) }}
          options={[
            { value: 'project', label: '项目' },
            { value: 'product', label: '产品' },
            { value: 'meeting', label: '会议' },
            { value: 'event', label: '活动' },
          ]}
        />
        <Select
          allowClear
          placeholder="状态"
          style={{ width: 160 }}
          value={status}
          onChange={(v) => { setStatus(v); setPage(1) }}
          options={[
            { value: 0, label: '审核中' },
            { value: 1, label: '展示中' },
            { value: 2, label: '已下架（含待恢复）' },
          ]}
        />
        <Button
          onClick={() => {
            setStatus(2)
            setTrashed(false)
            setPage(1)
          }}
        >
          恢复审核
        </Button>
        <Button onClick={() => void reload()}>刷新</Button>
        <Button type={trashed ? 'primary' : 'default'} onClick={() => { setTrashed(!trashed); setPage(1) }}>
          {trashed ? '返回内容列表' : '回收站'}
        </Button>
        <Button
          type="primary"
          disabled={trashed || !selectedRows.some((r) => r.status === 0)}
          onClick={() => setBatch({ action: 'approve' })}
        >
          批量通过{selectedRows.filter((r) => r.status === 0).length > 0 ? `（${selectedRows.filter((r) => r.status === 0).length}）` : ''}
        </Button>
        <Button
          disabled={trashed || !selectedRows.some((r) => r.status === 1)}
          onClick={() => setBatch({ action: 'takedown' })}
        >
          批量下架{selectedRows.filter((r) => r.status === 1).length > 0 ? `（${selectedRows.filter((r) => r.status === 1).length}）` : ''}
        </Button>
        <Button
          danger
          disabled={trashed || selectedRows.length === 0 || !selectedRows.every((r) => isDeletable(r))}
          onClick={() => setBatch({ action: 'delete' })}
        >
          批量删除{selectedRows.filter((r) => isDeletable(r)).length > 0 ? `（${selectedRows.filter((r) => isDeletable(r)).length}）` : ''}
        </Button>
      </Space>
      <Table
        rowKey="id"
        loading={loading}
        columns={columns}
        dataSource={rows}
        size="small"
        pagination={{ current: page, pageSize: 20, total, showSizeChanger: false, onChange: setPage }}
        rowSelection={
          trashed
            ? undefined
            : { selectedRowKeys: selected, onChange: (keys) => setSelected(keys.map(String)) }
        }
      />
      <Modal
        title="下架内容"
        open={!!target}
        onOk={() => void confirmTakedown()}
        onCancel={() => setTarget(null)}
        okText="确认下架"
        okButtonProps={{ danger: true }}
      >
        <Input.TextArea
          rows={3}
          placeholder="下架原因"
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
      </Modal>
      <Modal
        title={review?.approve ? '通过审核' : '驳回内容'}
        open={!!review}
        onOk={() => void confirmReview()}
        onCancel={() => setReview(null)}
        okText="确认"
        okButtonProps={{ danger: review ? !review.approve : false }}
      >
        <Input.TextArea
          rows={3}
          placeholder={review?.approve ? '备注（可选）' : '驳回原因（必填）'}
          value={reviewReason}
          onChange={(e) => setReviewReason(e.target.value)}
        />
      </Modal>
      <Modal
        title={
          batch?.action === 'approve'
            ? `批量通过（${selectedRows.filter((r) => r.status === 0).length}）`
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
          <Input.TextArea rows={3} placeholder="批量通过备注（可选）" value={batchReason} onChange={(e) => setBatchReason(e.target.value)} />
        ) : batch?.action === 'takedown' ? (
          <Input.TextArea rows={3} placeholder="批量下架原因（必填）" value={batchReason} onChange={(e) => setBatchReason(e.target.value)} />
        ) : (
          <p style={{ color: '#888' }}>仅已驳回或已下架的内容可以删除，删除后进入回收站。</p>
        )}
      </Modal>
      <Modal
        title="内容详情"
        open={!!detail || detailLoading}
        onCancel={() => setDetail(null)}
        footer={null}
        width={760}
      >
        {detailLoading ? (
          <Spin />
        ) : detail ? (
          <Descriptions column={1} bordered size="small">
            <Descriptions.Item label="ID">{detail.id}</Descriptions.Item>
            <Descriptions.Item label="类型">{kindText(detail.kind)}</Descriptions.Item>
            <Descriptions.Item label="标题">{detail.title || '—'}</Descriptions.Item>
            <Descriptions.Item label="状态">{statusText(detail)}</Descriptions.Item>
            <Descriptions.Item label="待处理">
              {detail.pending_action === 'revision' ? '修改待审核' : detail.pending_action === 'delete' ? '删除待审核' : detail.pending_action === 'restore' ? '恢复待审核' : '—'}
            </Descriptions.Item>
            <Descriptions.Item label="创建时间">{fmtTime(detail.created_at)}</Descriptions.Item>
            <Descriptions.Item label="所属人">
              {detail.owner_ref
                ? detail.owner_name
                  ? `${detail.owner_name}${detail.owner_phone ? `（${detail.owner_phone}）` : ''}`
                  : ownerMap[detail.owner_ref.id]
                    ? `${ownerMap[detail.owner_ref.id].name}（${ownerMap[detail.owner_ref.id].phone}）`
                    : detail.owner_ref.id
                : '—'}
            </Descriptions.Item>
            <Descriptions.Item label="区域">{regions.find((r) => r.code === detail.region_code)?.label ?? detail.region_code ?? '—'}</Descriptions.Item>
            <Descriptions.Item label="开始时间">{fmtDateTime(detail.fields?.start_at)}</Descriptions.Item>
            <Descriptions.Item label="结束时间">{fmtDateTime(detail.fields?.end_at)}</Descriptions.Item>
            <Descriptions.Item label="驳回/下架原因">{detail.reject_reason || '—'}</Descriptions.Item>
            {Object.entries(detail.fields ?? {})
              .filter(([k]) => k !== 'start_at' && k !== 'end_at')
              .map(([k, v]) => (
                <Descriptions.Item key={k} label={fieldLabel(k)}>
                  {isMediaField(k) ? (
                    <MediaValue ids={mediaIDs(v)} />
                  ) : (
                    <div style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>{formatValue(v)}</div>
                  )}
                </Descriptions.Item>
              ))}
          </Descriptions>
        ) : null}
        {previous ? (
          <div style={{ marginTop: 16 }}>
            <h4>修改前内容（待审核 / 已驳回）</h4>
            <Descriptions column={2} bordered size="small">
              <Descriptions.Item label="标题">{previous.title || '—'}</Descriptions.Item>
              <Descriptions.Item label="区域">{previous.region_code || '—'}</Descriptions.Item>
              {Object.entries(previous.fields ?? {}).map(([k, v]) => {
                const changed = formatValue(v) !== formatValue(detail?.fields?.[k])
                return (
                  <Descriptions.Item
                    key={`prev-${k}`}
                    label={
                      <Space size={4}>
                        {fieldLabel(k)}
                        {changed ? <Tag color="red">变更</Tag> : null}
                      </Space>
                    }
                  >
                    <div style={{ whiteSpace: 'pre-wrap' }}>
                      修改前：{isMediaField(k) ? mediaIDs(v).join(', ') || '—' : formatValue(v)}
                    </div>
                    {changed ? (
                      <div style={{ whiteSpace: 'pre-wrap', color: '#cf1322' }}>
                        当前：{isMediaField(k) ? mediaIDs(detail?.fields?.[k]).join(', ') || '—' : formatValue(detail?.fields?.[k])}
                      </div>
                    ) : null}
                  </Descriptions.Item>
                )
              })}
            </Descriptions>
          </div>
        ) : null}
        {signups.length > 0 ? (
          <div style={{ marginTop: 16 }}>
            <h4>报名名单（{signups.length}）</h4>
            <Table
              rowKey="user_id"
              size="small"
              pagination={false}
              dataSource={signups}
              columns={[
                { title: '用户ID', dataIndex: 'user_id' },
                { title: '昵称', dataIndex: 'nickname', render: (v: string) => v || '—' },
                { title: '报名时间', dataIndex: 'signed_up_at', render: (v: string) => new Date(v).toLocaleString() },
              ]}
            />
          </div>
        ) : null}
      </Modal>
    </>
  )
}
