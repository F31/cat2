import { useCallback, useEffect, useState } from 'react'
import { Button, Descriptions, Input, Modal, Space, Tabs, Tag, message } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { adminApi, type AdminCert, type RealnameDetail } from '../api/admin'
import DataTable from '../components/DataTable'
import MediaThumb from '../components/MediaThumb'

const CERT_TYPE: Record<number, string> = { 1: '实名认证', 2: '个人认证', 3: '个人组织认证', 4: '企业认证', 5: '机构认证', 6: '组织关系认证' }
const FIELD_LABEL: Record<string, string> = {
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
  ocr_id_match: '证件号一致',
  ocr_name_match: '姓名一致',
  ocr_quality: '证件照片质量',
  ocr_status: 'OCR 比对结果',
}

// 把 OCR 等布尔/枚举值转成中文，避免列表里直接显示 true / pass。
function formatExtraValue(key: string, value: unknown): string {
  const raw = String(value ?? '')
  if (key === 'ocr_id_match' || key === 'ocr_name_match') {
    if (raw === 'true') return '一致'
    if (raw === 'false') return '不一致'
    return raw
  }
  if (key === 'ocr_quality') {
    if (raw === 'pass') return '清晰可用'
    if (raw === 'warn') return '有告警（建议人工核对）'
    if (raw === 'fail') return '不通过'
    return raw
  }
  if (raw === 'true') return '是'
  if (raw === 'false') return '否'
  return raw
}

const CERT_STATUS: Record<number, { text: string; color: string }> = {
  0: { text: '待审核', color: 'orange' },
  1: { text: '已通过', color: 'green' },
  2: { text: '已驳回', color: 'red' },
}

// 认证审核（p4 §8.1 verify）：平台队列，审核结论写审计；企业审核入口在小程序。
export default function VerifyCerts({ fixedType = 0, group }: { fixedType?: number; group?: 'personal' | 'org' }) {
  const tabs = group === 'personal'
    ? [
        // 「全部」置首并作为默认：此前默认停在实名认证，type=2/3 的待审记录被 tab 藏起来，
        // 运营会误以为"后台没有审核记录"。
        { key: 0, label: '全部' },
        { key: 1, label: '实名认证' },
        { key: 2, label: '个人资质认证' },
        { key: 3, label: '个人组织认证' },
      ]
    : group === 'org'
      ? [
          { key: 0, label: '全部' },
          { key: 5, label: '机构认证' },
          { key: 4, label: '企业认证' },
        ]
      : []
  const [activeType, setActiveType] = useState(fixedType || (tabs[0]?.key ?? 0))
  const [rows, setRows] = useState<AdminCert[]>([])
  // 列表搜索：用户 ID / 姓名 / 企业名 / 机构名 / 证件号
  const [keyword, setKeyword] = useState('')
  // 撤销已通过认证
  const [revoke, setRevoke] = useState<AdminCert | null>(null)
  const [revokeReason, setRevokeReason] = useState('')
  const [loading, setLoading] = useState(false)
  const [action, setAction] = useState<{ cert: AdminCert; pass: boolean } | null>(null)
  const [reason, setReason] = useState('')
  const [realname, setRealname] = useState<RealnameDetail | null>(null)
  const [detailCert, setDetailCert] = useState<AdminCert | null>(null)
  const [realnameReason, setRealnameReason] = useState('')
  const [realnameLoading, setRealnameLoading] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await adminApi.adminCerts(activeType, -1)
      setRows(res.items ?? [])
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [activeType])

  useEffect(() => {
    setActiveType(fixedType || (group === 'org' ? 5 : group === 'personal' ? 1 : 0))
  }, [fixedType, group])

  useEffect(() => {
    void load()
  }, [load])

  const confirm = async () => {
    if (!action) return
    if (!action.pass && !reason.trim()) {
      message.warning('驳回必须填写原因')
      return
    }
    try {
      await adminApi.reviewCert(action.cert.id, action.pass, reason)
      message.success('已处理')
      setAction(null)
      setReason('')
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '操作失败')
    }
  }

  const submitRevoke = async () => {
    if (!revoke) return
    if (!revokeReason.trim()) {
      message.warning('撤销认证必须填写原因')
      return
    }
    try {
      await adminApi.revokeCert(revoke.id, revokeReason.trim())
      message.success('已撤销认证，账号回到未认证状态')
      setRevoke(null)
      setRevokeReason('')
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '操作失败')
    }
  }

  const openRealname = async (cert: AdminCert) => {
    setRealnameLoading(true)
    try {
      const detail = await adminApi.realnameDetail(cert.id)
      setRealname(detail)
      setRealnameReason('')
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载实名详情失败')
    } finally {
      setRealnameLoading(false)
    }
  }

  const reviewRealname = async (pass: boolean) => {
    if (!realname) return
    if (!pass && !realnameReason.trim()) {
      message.warning('驳回必须填写原因')
      return
    }
    try {
      await adminApi.reviewCert(realname.cert_id, pass, realnameReason)
      message.success('已处理')
      setRealname(null)
      setRealnameReason('')
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '操作失败')
    }
  }

  const columns: ColumnsType<AdminCert> = [
    { title: '认证ID', dataIndex: 'id' },
    {
      title: '姓名 / 主体',
      render: (_, r) =>
        r.applicant_name || r.extra?.real_name || r.extra?.company_name || r.extra?.org_name || r.user_id,
    },
    { title: '类型', dataIndex: 'cert_type', render: (v: number) => CERT_TYPE[v] ?? v },
    {
      title: '申请信息',
      render: (_, r) => (
        <div style={{ fontSize: 12, maxWidth: 320 }}>
          {r.target_org_name ? <div>目标组织：{r.target_org_name}</div> : null}
          {r.anchor_org_name ? <div>主体组织：{r.anchor_org_name}</div> : null}
          {Object.entries(r.extra ?? {})
            .filter(([k, v]) => k !== 'ocr_status' && String(v ?? '').trim())
            .map(([k, v]) => (
              <div key={k}>
                {FIELD_LABEL[k] ?? k}：{formatExtraValue(k, v)}
              </div>
            ))}
          {Object.keys(r.extra ?? {}).filter((k) => k !== 'ocr_status').length === 0 ? '—' : null}
        </div>
      ),
    },
    {
      title: '资质材料',
      render: (_, r) => (
        <Space wrap>
          {(r.material_file_ids ?? []).length === 0
            ? '—'
            : (r.material_file_ids ?? []).map((id) => (
                <MediaThumb key={id} id={id} width={76} height={54} />
              ))}
        </Space>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      render: (v: number) => <Tag color={CERT_STATUS[v]?.color}>{CERT_STATUS[v]?.text ?? v}</Tag>,
    },
    {
      title: '提交时间',
      dataIndex: 'submitted_at',
      render: (v: string) => (v ? v.slice(0, 19).replace('T', ' ') : '—'),
    },
    {
      title: '操作',
      render: (_, r) => (
        <Space>
          {r.cert_type === 1 ? (
            <Button size="small" type="primary" loading={realnameLoading} onClick={() => void openRealname(r)}>
              查看实名
            </Button>
          ) : (
            <Button size="small" onClick={() => setDetailCert(r)}>
              查看详情
            </Button>
          )}
          {r.cert_type !== 1 && r.status === 0 ? (
            <>
              <Button size="small" type="primary" onClick={() => setAction({ cert: r, pass: true })}>
                通过
              </Button>
              <Button size="small" danger onClick={() => setAction({ cert: r, pass: false })}>
                驳回
              </Button>
            </>
          ) : null}
          {r.status === 1 ? (
            <Button size="small" danger onClick={() => { setRevoke(r); setRevokeReason('') }}>
              撤销认证
            </Button>
          ) : null}
        </Space>
      ),
    },
  ]

  const kw = keyword.trim().toLowerCase()
  const visible = kw
    ? rows.filter((r) =>
        [
          r.user_id,
          String(r.cert_type),
          r.applicant_name ?? '',
          r.target_org_name ?? '',
          r.anchor_org_name ?? '',
          JSON.stringify(r.extra ?? ''),
        ]
          .join(' ')
          .toLowerCase()
          .includes(kw),
      )
    : rows

  return (
    <>
      {tabs.length > 0 ? (
        <Tabs
          activeKey={String(activeType)}
          onChange={(k) => setActiveType(Number(k))}
          items={tabs.map((t) => ({ key: String(t.key), label: t.label }))}
        />
      ) : null}
      <Space style={{ marginBottom: 16 }}>
        <Input.Search
          allowClear
          placeholder="搜索用户ID / 姓名 / 企业名 / 机构名 / 证件号"
          style={{ width: 320 }}
          value={keyword}
          onChange={(e) => setKeyword(e.target.value)}
        />
        <Button onClick={() => void load()}>刷新队列</Button>
      </Space>
      <DataTable
        rowKey="id"
        loading={loading}
        columns={columns}
        dataSource={visible}
        pagination={{ pageSize: 10, showSizeChanger: true, pageSizeOptions: [10, 20], showTotal: (t) => `共 ${t} 条` }}
      />
      <Modal
        title="撤销认证"
        open={!!revoke}
        onOk={() => void submitRevoke()}
        onCancel={() => setRevoke(null)}
        okText="确认撤销"
        okButtonProps={{ danger: true }}
      >
        <p>
          用户 {revoke?.user_id} · {revoke ? (CERT_TYPE[revoke.cert_type] ?? '认证') : ''}
        </p>
        <p style={{ color: '#cf1322' }}>
          撤销后该账号回到「未认证」，对应标识与权限立即失效（实名撤销后将不能发布/建圈/建立方），可重新提交认证。
        </p>
        <Input.TextArea
          rows={3}
          placeholder="撤销原因（必填，用户可见）"
          value={revokeReason}
          onChange={(e) => setRevokeReason(e.target.value)}
        />
      </Modal>

      <Modal
        title={action?.pass ? '通过认证' : '驳回认证'}
        open={!!action}
        onOk={() => void confirm()}
        onCancel={() => setAction(null)}
        okText="确认"
        okButtonProps={{ danger: !action?.pass }}
      >
        <Input.TextArea
          rows={3}
          placeholder={action?.pass ? '备注（可选）' : '驳回原因（必填）'}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
      </Modal>

      <Modal
        title="实名审核详情"
        open={!!realname}
        onCancel={() => setRealname(null)}
        footer={
          <Space>
            <Button danger onClick={() => void reviewRealname(false)}>
              驳回
            </Button>
            <Button type="primary" onClick={() => void reviewRealname(true)}>
              通过
            </Button>
          </Space>
        }
        width={680}
      >
        {realname ? (
          <>
            <Descriptions column={1} bordered size="small">
              <Descriptions.Item label="用户 ID">{realname.user_id}</Descriptions.Item>
              <Descriptions.Item label="姓名">{realname.real_name || '—'}</Descriptions.Item>
              <Descriptions.Item label="身份证号">{realname.id_card_no || '—'}</Descriptions.Item>
              <Descriptions.Item label="提交时间">
                {realname.submitted_at ? realname.submitted_at.slice(0, 19).replace('T', ' ') : '—'}
              </Descriptions.Item>
              {realname.extra?.ocr_status ? (
                <Descriptions.Item label="OCR 预检">
                  <Space>
                    <Tag
                      color={
                        realname.extra.ocr_status === 'match'
                          ? 'green'
                          : realname.extra.ocr_status === 'mismatch'
                            ? 'red'
                            : 'orange'
                      }
                    >
                      {realname.extra.ocr_status === 'match'
                        ? '一致'
                        : realname.extra.ocr_status === 'mismatch'
                          ? '不一致'
                          : '识别失败'}
                    </Tag>
                    {realname.extra.ocr_quality ? <Tag>质量：{realname.extra.ocr_quality}</Tag> : null}
                  </Space>
                </Descriptions.Item>
              ) : null}
              {realname.extra?.ocr_status === 'match' || realname.extra?.ocr_status === 'mismatch' ? (
                <Descriptions.Item label="OCR 比对">
                  姓名：{realname.extra.ocr_name_match === 'true' ? '一致' : '不一致'}；
                  证件号：{realname.extra.ocr_id_match === 'true' ? '一致' : '不一致'}
                </Descriptions.Item>
              ) : null}
              {realname.extra?.ocr_warnings ? (
                <Descriptions.Item label="OCR 警告">{realname.extra.ocr_warnings}</Descriptions.Item>
              ) : null}
            </Descriptions>
            <div style={{ margin: '12px 0' }}>
              <Space wrap size="large">
                {(realname.material_file_ids ?? []).map((id, i) => (
                  <div key={id} style={{ textAlign: 'center' }}>
                    <MediaThumb id={id} width={220} height={150} />
                    <div style={{ fontSize: 12, color: '#666', marginTop: 4 }}>
                      {i === 0 ? '身份证人像面' : '身份证国徽面'}
                    </div>
                  </div>
                ))}
                {(realname.material_file_ids ?? []).length === 0 ? <Tag>无材料</Tag> : null}
              </Space>
            </div>
            <p style={{ color: '#888', fontSize: 12 }}>查看实名详情已写入审计；请仅用于本次审核。</p>
            <Input.TextArea
              rows={3}
              placeholder="驳回原因（驳回必填）"
              value={realnameReason}
              onChange={(e) => setRealnameReason(e.target.value)}
            />
          </>
        ) : null}
      </Modal>

      <Modal title="认证详情" open={!!detailCert} onCancel={() => setDetailCert(null)} footer={null} width={680}>
        {detailCert ? (
          <>
            <Descriptions column={1} bordered size="small">
              <Descriptions.Item label="认证 ID">{detailCert.id}</Descriptions.Item>
              <Descriptions.Item label="用户 ID">{detailCert.user_id}</Descriptions.Item>
              <Descriptions.Item label="类型">{CERT_TYPE[detailCert.cert_type] ?? detailCert.cert_type}</Descriptions.Item>
              <Descriptions.Item label="状态">
                <Tag color={CERT_STATUS[detailCert.status]?.color}>
                  {CERT_STATUS[detailCert.status]?.text ?? detailCert.status}
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label="提交时间">
                {detailCert.submitted_at ? detailCert.submitted_at.slice(0, 19).replace('T', ' ') : '—'}
              </Descriptions.Item>
              {detailCert.applicant_name ? (
                <Descriptions.Item label="申请人 / 组织">{detailCert.applicant_name}</Descriptions.Item>
              ) : null}
              {detailCert.target_org_name ? (
                <Descriptions.Item label="目标 / 关联组织">{detailCert.target_org_name}</Descriptions.Item>
              ) : null}
              {detailCert.anchor_org_name ? (
                <Descriptions.Item label="主体组织">{detailCert.anchor_org_name}</Descriptions.Item>
              ) : null}
              {Object.entries(detailCert.extra ?? {}).map(([k, v]) => (
                <Descriptions.Item key={k} label={FIELD_LABEL[k] ?? k}>
                  {v ? formatExtraValue(k, v) : '—'}
                </Descriptions.Item>
              ))}
            </Descriptions>
            <div style={{ marginTop: 12 }}>
              <Space wrap size="large">
                {(detailCert.material_file_ids ?? []).map((id) => (
                  <MediaThumb key={id} id={id} width={180} height={130} />
                ))}
                {(detailCert.material_file_ids ?? []).length === 0 ? <Tag>无材料</Tag> : null}
              </Space>
            </div>
          </>
        ) : null}
      </Modal>
    </>
  )
}
