import { useCallback, useEffect, useState } from 'react'
import { Button, Card, Image, Input, Modal, Space, Table, Tag, Typography, message } from 'antd'
import { mediaApi } from '../api/media'
import type { ColumnsType } from 'antd/es/table'
import { profileApi, type AdminOnboarding } from '../api/profile'

const TYPE: Record<number, string> = { 1: '个人', 2: '企业/机构' }

// 入驻审核：个人只核"姓名+头像"是否真实；组织必须核营业执照/资质（关键）。
// 通过后用户获得关注/收藏、入圈、看完整名片的权益；驳回退回注册用户权限。
// 资质材料预览：管理端通过 /admin/v1/media/{id} 换取对象 URL 后展示
function LicensePreview({ ids, label }: { ids?: string[]; label: string }) {
  const [urls, setUrls] = useState<Record<string, string>>({})
  useEffect(() => {
    let alive = true
    void (async () => {
      const next: Record<string, string> = {}
      for (const id of ids ?? []) {
        try {
          next[id] = await mediaApi.adminMediaObjectURL(id)
        } catch {
          /* 忽略单张失败 */
        }
      }
      if (alive) setUrls(next)
    })()
    return () => {
      alive = false
      Object.values(urls).forEach((u) => URL.revokeObjectURL(u))
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [(ids ?? []).join(',')])
  if (!ids || ids.length === 0) return null
  return (
    <div style={{ marginTop: 8 }}>
      <div>{label}</div>
      <Space wrap>
        {ids.map((id) => (
          <Image key={id} width={96} src={urls[id]} fallback="" style={{ objectFit: 'cover' }} />
        ))}
      </Space>
    </div>
  )
}

export default function Onboardings() {
  const [rows, setRows] = useState<AdminOnboarding[]>([])
  const [loading, setLoading] = useState(false)
  const [status, setStatus] = useState(0)
  const [action, setAction] = useState<{ row: AdminOnboarding; pass: boolean } | null>(null)
  const [revoke, setRevoke] = useState<{ row: AdminOnboarding } | null>(null)
  const [revokeReason, setRevokeReason] = useState('')
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)

  const load = useCallback(async (st: number) => {
    setLoading(true)
    try {
      const res = await profileApi.onboardings(st)
      setRows(res.items ?? [])
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load(status)
  }, [load, status])

  const submitRevoke = async () => {
    if (!revoke) return
    if (!revokeReason.trim()) {
      message.warning('撤销入驻必须填写原因（用户可见）')
      return
    }
    setSaving(true)
    try {
      await profileApi.revokeOnboarding(revoke.row.id, revokeReason.trim())
      message.success('已撤销入驻，账号回到未入驻状态')
      setRevoke(null)
      setRevokeReason('')
      void load(status)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '操作失败')
    } finally {
      setSaving(false)
    }
  }

  const submit = async () => {
    if (!action) return
    if (!action.pass && !reason.trim()) {
      message.warning('驳回时必须填写原因')
      return
    }
    setSaving(true)
    try {
      await profileApi.reviewOnboarding(action.row.id, action.pass, reason.trim())
      message.success(action.pass ? '已通过' : '已驳回')
      setAction(null)
      setReason('')
      void load(status)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '操作失败')
    } finally {
      setSaving(false)
    }
  }

  const columns: ColumnsType<AdminOnboarding> = [
    {
      title: '申请人',
      render: (_, r) => (
        <div>
          <div>{r.name || `用户 ${r.user_id}`}</div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            ID {r.user_id}
          </Typography.Text>
        </div>
      ),
    },
    { title: '身份', dataIndex: 'identity_type', width: 110, render: (v: number) => TYPE[v] ?? v },
    {
      title: '组织 / 资质',
      render: (_, r) =>
        r.identity_type === 2 ? (
          <div>
            <div>{r.org_name || '-'}</div>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              资质材料 {r.license_file_ids?.length ?? 0} 份
            </Typography.Text>
          </div>
        ) : (
          <Typography.Text type="secondary">个人（姓名/头像）</Typography.Text>
        ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 100,
      render: (v: number) => (
        <Tag color={v === 0 ? 'gold' : v === 1 ? 'green' : 'red'}>{v === 0 ? '待审' : v === 1 ? '已通过' : '已驳回'}</Tag>
      ),
    },
    { title: '提交时间', dataIndex: 'created_at', width: 170, render: (v?: string) => v?.slice(0, 16).replace('T', ' ') ?? '-' },
    {
      title: '操作',
      width: 160,
      render: (_, r) =>
        r.status === 0 ? (
          <Space>
            <Button size="small" type="primary" onClick={() => setAction({ row: r, pass: true })}>
              通过
            </Button>
            <Button size="small" danger onClick={() => setAction({ row: r, pass: false })}>
              驳回
            </Button>
          </Space>
        ) : (
          <Typography.Text type="secondary">{r.reject_reason || '已处理'}</Typography.Text>
        ),
    },
  ]

  columns.push({
    title: '撤销',
    width: 100,
    render: (_, r) =>
      r.status === 1 ? (
        <Button
          size="small"
          danger
          onClick={() => {
            setRevoke({ row: r })
            setRevokeReason('')
          }}
        >
          撤销入驻
        </Button>
      ) : null,
  })

  // 列表搜索：用户 ID / 姓名 / 组织名称 / 信用代码
  const [keyword, setKeyword] = useState('')
  const kw = keyword.trim().toLowerCase()
  const visible = kw
    ? rows.filter((r) =>
        [r.user_id, r.name, r.org_name, r.credit_code, r.intro]
          .filter(Boolean)
          .join(' ')
          .toLowerCase()
          .includes(kw),
      )
    : rows

  return (
    <Card
      title="入驻审核"
      extra={
        <Space>
          <Input.Search
            allowClear
            placeholder="搜索用户ID / 姓名 / 组织名称 / 信用代码"
            style={{ width: 300 }}
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
          />
          <Button type={status === 0 ? 'primary' : 'default'} onClick={() => setStatus(0)}>
            待审
          </Button>
          <Button type={status === 1 ? 'primary' : 'default'} onClick={() => setStatus(1)}>
            已通过
          </Button>
          <Button type={status === 2 ? 'primary' : 'default'} onClick={() => setStatus(2)}>
            已驳回
          </Button>
          <Button onClick={() => void load(status)}>刷新</Button>
        </Space>
      }
    >
      <Typography.Paragraph type="secondary">
        人工审核为主、OCR 仅作辅助：个人核姓名/头像/区域/行业/身份标签/需求/简介；组织核名称/区域/行业/交付/需求/类型/资质/简介。
        通过后才有「关注/收藏、入圈、看完整名片」权益；驳回退回注册用户权限。
      </Typography.Paragraph>
      <Table
        rowKey="id"
        loading={loading}
        columns={columns}
        dataSource={visible}
        pagination={{ pageSize: 20 }}
        expandable={{
          expandedRowRender: (r) => (
            <div style={{ lineHeight: 1.9 }}>
              <div>区域：{r.region_code || '-'}</div>
              <div>行业：{(r.industry_codes ?? []).join('、') || '-'}</div>
              <div>合作需求：{(r.need_codes ?? []).join('、') || '-'}</div>
              {r.identity_type === 1 ? (
                <div>身份标签：{r.identity_tag || '-'}</div>
              ) : (
                <>
                  <div>组织类型：{r.org_type_code || '-'}</div>
                  <div>主要交付：{r.main_delivery || '-'}</div>
                  <div>资质材料：{r.license_file_ids?.length ?? 0} 份</div>
                </>
              )}
              <div>简介：{r.intro || '-'}</div>
              {r.identity_type === 2 ? (
                <div>
                  OCR 识别（辅助，不自动通过）：
                  {(() => {
                    const norm = (s?: string) => (s ?? '').replace(/\s|（|）|\(|\)/g, '').toUpperCase()
                    const nameBad = norm(r.org_name) && norm(r.ocr?.org_name) && norm(r.org_name) !== norm(r.ocr?.org_name)
                    const codeBad = norm(r.credit_code) && norm(r.ocr?.credit_code) && norm(r.credit_code) !== norm(r.ocr?.credit_code)
                    return nameBad || codeBad ? (
                      <Tag color="red" style={{ marginLeft: 8 }}>与填写值不一致</Tag>
                    ) : null
                  })()}
                  {r.ocr && Object.keys(r.ocr).length > 0 ? (
                    <>
                      名称 {r.ocr.org_name || '-'}；信用代码 {r.ocr.credit_code || '-'}；法人{' '}
                      {r.ocr.legal_person || '-'}；期限 {r.ocr.period || '-'}
                      {r.ocr.quality === 'warn' ? '（告警：复印件/翻拍，请重点核对）' : ''}
                    </>
                  ) : (
                    '未识别（转人工）'
                  )}
                </div>
              ) : null}
              <LicensePreview ids={r.license_file_ids} label="资质材料" />
            </div>
          ),
        }}
      />

      <Modal
        open={Boolean(revoke)}
        title="撤销入驻"
        onCancel={() => setRevoke(null)}
        onOk={() => void submitRevoke()}
        confirmLoading={saving}
        okText="确认撤销"
        okButtonProps={{ danger: true }}
      >
        <Typography.Paragraph>
          {revoke?.row.name || `用户 ${revoke?.row.user_id}`}
          {revoke?.row.identity_type === 2 ? `（${revoke?.row.org_name || '组织'}）` : ''}
        </Typography.Paragraph>
        <Typography.Paragraph type="danger">
          撤销后该账号回到「未入驻」：不能关注/收藏、不能发布/建圈/建立方，需要重新提交入驻审核。
        </Typography.Paragraph>
        <Input.TextArea
          rows={3}
          value={revokeReason}
          onChange={(e) => setRevokeReason(e.target.value)}
          placeholder="撤销原因（用户可见，必填）"
        />
      </Modal>

      <Modal
        open={Boolean(action)}
        title={action?.pass ? '通过入驻申请' : '驳回入驻申请'}
        onCancel={() => setAction(null)}
        onOk={() => void submit()}
        confirmLoading={saving}
        okText={action?.pass ? '通过' : '驳回'}
      >
        <Typography.Paragraph>
          {action?.row.name || `用户 ${action?.row.user_id}`}
          {action?.row.identity_type === 2 ? `（${action?.row.org_name || '组织'}）` : ''}
        </Typography.Paragraph>
        {!action?.pass ? (
          <Input.TextArea
            rows={3}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="驳回原因（申请人可见）"
          />
        ) : null}
      </Modal>
    </Card>
  )
}
