import { useCallback, useEffect, useState } from 'react'
import { Button, Descriptions, Input, Modal, Select, Space, Table, Tag, Upload, message } from 'antd'
import { adminApi, type AdminUser, type FeedbackItem } from '../api/admin'
import MediaThumb from '../components/MediaThumb'

const CATEGORY: Record<string, string> = {
  bug: '故障/Bug',
  feature: '功能需求',
  experience: '体验建议',
  other: '其他',
}
const STATUS: Record<number, { text: string; color: string }> = {
  0: { text: '待处理', color: 'orange' },
  1: { text: '处理中', color: 'blue' },
  2: { text: '已解决', color: 'green' },
  3: { text: '已关闭', color: 'default' },
}

// 用户反馈：小程序提交的 Bug/需求/体验，后台查看并处理。
export default function Feedback() {
  const [rows, setRows] = useState<FeedbackItem[]>([])
  const [userMap, setUserMap] = useState<Record<string, AdminUser & { real_name?: string }>>({})
  const [loading, setLoading] = useState(false)
  const [status, setStatus] = useState<string>('')
  const [category, setCategory] = useState<string>('')
  const [editing, setEditing] = useState<FeedbackItem | null>(null)
  const [isNew, setIsNew] = useState(false)
  const [draftUser, setDraftUser] = useState('')
  const [currentUserId, setCurrentUserId] = useState('')
  const [draftCategory, setDraftCategory] = useState('bug')
  const [draftContent, setDraftContent] = useState('')
  const [draftContact, setDraftContact] = useState('')
  const [draftImages, setDraftImages] = useState<string[]>([])
  const [uploading, setUploading] = useState(false)
  const [reply, setReply] = useState('')
  const [nextStatus, setNextStatus] = useState(1)
  const [saving, setSaving] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [res, users, me] = await Promise.all([
        adminApi.feedback({ status: status || undefined, category: category || undefined, limit: 200 }),
        adminApi
          .users({ limit: 200 })
          .then((r) => r.items ?? [])
          .catch(() => [] as AdminUser[]),
        adminApi.me().catch(() => null),
      ])
      setRows(res.items ?? [])
      setCurrentUserId(me?.user_id ?? '')
      const map: Record<string, AdminUser & { real_name?: string }> = {}
      for (const u of users) map[u.id] = u
      setUserMap(map)
    } catch (e) {
      message.error(e instanceof Error ? e.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [status, category])

  useEffect(() => {
    void load()
  }, [load])

  const open = (item: FeedbackItem) => {
    setIsNew(false)
    setEditing(item)
    setDraftUser(item.user_id)
    setDraftCategory(item.category)
    setDraftContent(item.content)
    setDraftContact(item.contact ?? '')
    setDraftImages(item.image_file_ids ?? [])
    setReply(item.reply ?? '')
    setNextStatus(item.status >= 2 ? item.status : 1)
  }

  const openNew = () => {
    setIsNew(true)
    setEditing({
      id: '',
      user_id: '',
      category: 'bug',
      content: '',
      contact: '',
      status: 0,
      reply: '',
      created_at: '',
      updated_at: '',
    })
    setDraftUser(currentUserId)
    setDraftCategory('bug')
    setDraftContent('')
    setDraftContact('')
    setDraftImages([])
    setReply('')
    setNextStatus(0)
  }

  const uploadImage = async (file: File) => {
    if (draftImages.length >= 3) {
      message.warning('最多上传 3 张图片')
      return
    }
    setUploading(true)
    try {
      const id = await adminApi.uploadAdminMedia(file)
      if (id) setDraftImages((prev) => [...prev, id].slice(0, 3))
    } catch (e) {
      message.error(e instanceof Error ? e.message : '图片上传失败')
    } finally {
      setUploading(false)
    }
  }

  const save = async () => {
    if (!editing) return
    if (!draftUser.trim() && !currentUserId) {
      message.warning('无法获取当前登录用户')
      return
    }
    if (!draftCategory) {
      message.warning('请选择分类')
      return
    }
    if (draftContent.trim().length < 5) {
      message.warning('反馈内容至少 5 个字')
      return
    }
    setSaving(true)
    try {
      if (isNew) {
        await adminApi.createFeedback({
          user_id: draftUser.trim() || currentUserId,
          category: draftCategory,
          content: draftContent.trim(),
          contact: draftContact.trim() || undefined,
          status: nextStatus,
          reply,
          image_file_ids: draftImages,
        })
        message.success('已新增')
      } else {
        await adminApi.updateFeedback(editing.id, {
          status: nextStatus,
          reply,
          category: draftCategory,
          content: draftContent.trim(),
          contact: draftContact.trim(),
          image_file_ids: draftImages,
        })
        message.success('已保存')
      }
      setEditing(null)
      void load()
    } catch (e) {
      message.error(e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <Space style={{ marginBottom: 16, display: 'flex', flexWrap: 'wrap' }} wrap>
        <Select
          allowClear
          placeholder="状态"
          style={{ width: 140 }}
          value={status || undefined}
          onChange={(v) => setStatus(v ?? '')}
          options={Object.entries(STATUS).map(([k, v]) => ({ value: k, label: v.text }))}
        />
        <Select
          allowClear
          placeholder="分类"
          style={{ width: 150 }}
          value={category || undefined}
          onChange={(v) => setCategory(v ?? '')}
          options={Object.entries(CATEGORY).map(([k, v]) => ({ value: k, label: v }))}
        />
        <Button onClick={() => void load()}>刷新</Button>
        <Button type="primary" style={{ marginLeft: 'auto' }} onClick={openNew}>
          新增
        </Button>
      </Space>
      <Table<FeedbackItem>
        rowKey="id"
        loading={loading}
        dataSource={rows}
        pagination={{ pageSize: 20 }}
        columns={[
          { title: 'ID', dataIndex: 'id', width: 180 },
          {
            title: '用户',
            width: 200,
            render: (_, r) => {
              const u = userMap[r.user_id]
              return (
                <div>
                  <div>{u?.real_name || u?.nickname || '—'}</div>
                  <div style={{ fontSize: 12, color: '#888' }}>
                    账号：{r.user_id}
                    {u?.phone_masked ? ` · ${u.phone_masked}` : ''}
                  </div>
                </div>
              )
            },
          },
          { title: '分类', dataIndex: 'category', width: 110, render: (v: string) => CATEGORY[v] ?? v },
          {
            title: '状态',
            dataIndex: 'status',
            width: 100,
            render: (v: number) => <Tag color={STATUS[v]?.color}>{STATUS[v]?.text ?? v}</Tag>,
          },
          { title: '内容', dataIndex: 'content', ellipsis: true },
          {
            title: '提交时间',
            dataIndex: 'created_at',
            width: 170,
            render: (v: string) => (v ? v.slice(0, 19).replace('T', ' ') : '—'),
          },
          {
            title: '操作',
            width: 110,
            render: (_, r) => (
              <Button size="small" type="primary" onClick={() => open(r)}>
                查看/处理
              </Button>
            ),
          },
        ]}
      />
      <Modal
        title={isNew ? '新增用户反馈' : '用户反馈'}
        open={!!editing}
        onCancel={() => setEditing(null)}
        onOk={() => void save()}
        confirmLoading={saving}
        okText="保存"
        width={640}
      >
        {editing ? (
          <Space direction="vertical" style={{ width: '100%' }} size="middle">
            {isNew ? (
              <Descriptions column={1} bordered size="small" labelStyle={{ width: 96 }}>
                <Descriptions.Item label="用户">
                  当前登录用户（{currentUserId || draftUser || '—'}）
                </Descriptions.Item>
              </Descriptions>
            ) : (
              <Descriptions column={1} bordered size="small" labelStyle={{ width: 96 }}>
                <Descriptions.Item label="用户">
                  {userMap[editing.user_id]?.real_name ||
                    userMap[editing.user_id]?.nickname ||
                    editing.user_id}
                </Descriptions.Item>
                <Descriptions.Item label="提交时间">
                  {editing.created_at ? editing.created_at.slice(0, 19).replace('T', ' ') : '—'}
                </Descriptions.Item>
              </Descriptions>
            )}
            <div>
              <div style={{ marginBottom: 8 }}>分类</div>
              <Select
                style={{ width: 200 }}
                value={draftCategory}
                onChange={(v) => setDraftCategory(v)}
                options={Object.entries(CATEGORY).map(([k, v]) => ({ value: k, label: v }))}
              />
            </div>
            <div>
              <div style={{ marginBottom: 8 }}>内容</div>
              <Input.TextArea
                rows={5}
                value={draftContent}
                onChange={(e) => setDraftContent(e.target.value)}
                placeholder="反馈内容（5–1000 字）"
              />
            </div>
            <div>
              <div style={{ marginBottom: 8 }}>联系方式（可选）</div>
              <Input
                value={draftContact}
                onChange={(e) => setDraftContact(e.target.value)}
                placeholder="手机号/微信等"
              />
            </div>
            <div>
              <div style={{ marginBottom: 8 }}>图片（最多 3 张）</div>
              <Space wrap align="start">
                {draftImages.map((id) => (
                  <div key={id} style={{ textAlign: 'center' }}>
                    <MediaThumb id={id} width={120} height={120} />
                    <Button
                      size="small"
                      danger
                      type="link"
                      onClick={() => setDraftImages((prev) => prev.filter((x) => x !== id))}
                    >
                      移除
                    </Button>
                  </div>
                ))}
                <Upload
                  accept="image/*"
                  showUploadList={false}
                  disabled={uploading || draftImages.length >= 3}
                  customRequest={({ file, onSuccess, onError }) => {
                    void uploadImage(file as File)
                      .then(() => onSuccess?.({}))
                      .catch((e) => onError?.(e as Error))
                  }}
                >
                  <Button loading={uploading} disabled={uploading || draftImages.length >= 3}>
                    上传图片
                  </Button>
                </Upload>
              </Space>
            </div>
            <div>
              <div style={{ marginBottom: 8 }}>处理状态</div>
              <Select
                style={{ width: 160 }}
                value={nextStatus}
                onChange={(v) => setNextStatus(v)}
                options={Object.entries(STATUS).map(([k, v]) => ({ value: Number(k), label: v.text }))}
              />
            </div>
            <div>
              <div style={{ marginBottom: 8 }}>回复用户（可选）</div>
              <Input.TextArea rows={4} value={reply} onChange={(e) => setReply(e.target.value)} placeholder="填写处理说明/回复内容" />
            </div>
          </Space>
        ) : null}
      </Modal>
    </>
  )
}
