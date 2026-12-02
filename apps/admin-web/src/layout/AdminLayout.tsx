import { useCallback, useEffect, useMemo, useState } from 'react'
import { Layout, Menu, Button, Space, Dropdown, Modal, Descriptions, Tag, Form, Input, message, theme } from 'antd'
import type { MenuProps } from 'antd'
import { Outlet, useLocation, useNavigate } from 'react-router-dom'
import { Alert } from 'antd'
import { clearToken } from '../auth'
import { adminApi, type AdminMenu } from '../api/admin'
import RequirePerm from '../components/RequirePerm'
import { useAdminMenus } from '../hooks/useAdminMenus'

const { Header, Sider, Content } = Layout

type GroupInfo = { key: string; label: string; order: number }
type Me = { user_id: string; nickname: string; super: boolean; roles: Array<{ code: string; name: string }> }
type PasswordForm = { old_password: string; new_password: string; confirm_password: string }

function groupsFromItems(items: AdminMenu[]): GroupInfo[] {
  const m = new Map<string, GroupInfo>()
  for (const it of items) {
    if (!it.group) continue
    if (!m.has(it.group)) m.set(it.group, { key: it.group, label: it.group_label || it.group, order: it.group_order ?? 99 })
  }
  return [...m.values()].sort((a, b) => a.order - b.order)
}

function matchIn(items: AdminMenu[], pathname: string): AdminMenu | undefined {
  return items.find((i) => !i.path.startsWith('/m/') && (pathname === i.path || pathname.startsWith(`${i.path}/`)))
}

function groupForPath(items: AdminMenu[], pathname: string): GroupInfo | undefined {
  const hit = matchIn(items, pathname)
  if (!hit?.group) return undefined
  return { key: hit.group, label: hit.group_label || hit.group, order: hit.group_order ?? 99 }
}

function firstLeaf(items: AdminMenu[]): AdminMenu | undefined {
  const byParent = new Map<string, AdminMenu[]>()
  for (const it of items) {
    const p = it.parent_key || ''
    byParent.set(p, [...(byParent.get(p) ?? []), it])
  }
  const walk = (parent: string): AdminMenu | undefined => {
    for (const it of byParent.get(parent) ?? []) {
      if (it.path.startsWith('/m/')) {
        const child = walk(it.key)
        if (child) return child
      } else {
        return it
      }
    }
    return undefined
  }
  return walk('')
}

function treeOf(items: AdminMenu[]): MenuProps['items'] {
  const byParent = new Map<string, AdminMenu[]>()
  for (const it of items) {
    const p = it.parent_key || ''
    byParent.set(p, [...(byParent.get(p) ?? []), it])
  }
  const node = (it: AdminMenu): NonNullable<MenuProps['items']>[number] => {
    const children = byParent.get(it.key) ?? []
    if (children.length > 0) {
      return { key: it.key, label: it.label, children: children.map(node) }
    }
    return { key: it.path, label: it.label }
  }
  return (byParent.get('') ?? []).map(node)
}

// 后台壳：顶部一级菜单 + 左侧按分组动态获取的二/三级菜单树（三级默认折叠）。
export default function AdminLayout() {
  const navigate = useNavigate()
  const location = useLocation()
  const { token } = theme.useToken()
  const [allItems, setAllItems] = useState<AdminMenu[]>([])
  const [topGroups, setTopGroups] = useState<GroupInfo[]>([])
  const { items: menuItems, loading: menuLoading, error: menuError, reload: reloadMenus } = useAdminMenus()
  const [groupItems, setGroupItems] = useState<AdminMenu[]>([])
  const [activeGroup, setActiveGroup] = useState('')
  const [openGroups, setOpenGroups] = useState<string[]>([])
  const [me, setMe] = useState<Me | null>(null)
  const [infoOpen, setInfoOpen] = useState(false)
  const [aboutOpen, setAboutOpen] = useState(false)
  const [passwordOpen, setPasswordOpen] = useState(false)
  const [passwordSaving, setPasswordSaving] = useState(false)
  const [passwordForm] = Form.useForm<PasswordForm>()

  const loadGroup = useCallback(
    async (key: string, goFirst: boolean) => {
      try {
        const res = await adminApi.menus(key)
        const items = res.items ?? []
        setGroupItems(items)
        setActiveGroup(key)
        const leaf = firstLeaf(items)
        setOpenGroups([]) // 三级菜单默认折叠
        if (goFirst && leaf) navigate(leaf.path)
      } catch {
        /* 保持当前菜单 */
      }
    },
    [navigate],
  )

  // 菜单来自 useAdminMenus（服务端已按权限过滤）；不再回退静态菜单，
  // 否则无权限的入口会被"假菜单"暴露出来。
  useEffect(() => {
    if (menuItems.length === 0) {
      setAllItems([])
      setTopGroups([])
      return
    }
    setAllItems(menuItems)
    setTopGroups(groupsFromItems(menuItems))
    const g = groupForPath(menuItems, location.pathname)
    if (g) void loadGroup(g.key, false)
  }, [menuItems])

  useEffect(() => {
    void (async () => {
      try {
        setMe(await adminApi.me())
      } catch {
        /* 未登录/接口不可用 */
      }
    })()
    // 仅在首次挂载时初始化；后续路由变化由下面的 effect 处理。
  }, [])

  const activeItem = useMemo(() => matchIn(groupItems, location.pathname), [groupItems, location.pathname])

  useEffect(() => {
    if (activeItem) return
    const g = groupForPath(allItems, location.pathname)
    if (g && g.key !== activeGroup) void loadGroup(g.key, false)
  }, [location.pathname, activeItem, allItems, activeGroup, loadGroup])

  const topItems: MenuProps['items'] = topGroups.map((g) => ({ key: g.key, label: g.label }))
  const treeItems = useMemo(() => treeOf(groupItems), [groupItems])

  const logout = () => {
    clearToken()
    navigate('/login', { replace: true })
  }

  const openPassword = () => {
    passwordForm.resetFields()
    setPasswordOpen(true)
  }

  const submitPassword = async (v: PasswordForm) => {
    setPasswordSaving(true)
    try {
      await adminApi.changePassword(v.old_password, v.new_password)
      message.success('密码已修改，请重新登录')
      setPasswordOpen(false)
      passwordForm.resetFields()
      clearToken()
      navigate('/login', { replace: true })
    } catch (e) {
      message.error(e instanceof Error ? e.message : '修改密码失败')
    } finally {
      setPasswordSaving(false)
    }
  }

  const roleText = me?.super ? '超级管理员' : me?.roles?.map((r) => r.name).join(' / ') || '后台用户'
  const displayName = me?.nickname || (me ? `用户#${me.user_id}` : '未登录')

  const userMenu: MenuProps['items'] = [
    { key: 'info', label: '用户信息' },
    { key: 'password', label: '修改密码' },
    { key: 'about', label: '关于' },
    { type: 'divider' },
    { key: 'logout', label: '退出登录' },
  ]

  return (
    <Layout style={{ height: '100vh', overflow: 'hidden' }}>
      <Header
        className="admin-header"
        style={{
          background: token.colorBgContainer,
          borderBottom: `1px solid ${token.colorBorderSecondary}`,
          display: 'flex',
          alignItems: 'center',
          paddingInline: 16,
          gap: 16,
        }}
      >
        <div
          className="admin-brand"
          onClick={() => navigate('/dashboard')}
          style={{ color: token.colorText, fontWeight: 600, whiteSpace: 'nowrap', cursor: 'pointer' }}
        >
          <img className="admin-brand__logo" src="/brand-logo.png" alt="猫平方 CAT² CONSOLE" />
        </div>
        <Menu
          theme="dark"
          mode="horizontal"
          selectedKeys={activeItem?.group ? [activeItem.group] : []}
          items={topItems}
          onClick={(e) => void loadGroup(String(e.key), true)}
          style={{ flex: 1, minWidth: 0, background: 'transparent', borderBottom: 'none' }}
        />
        <Dropdown
          trigger={['click']}
          menu={{
            items: userMenu,
            onClick: ({ key }) => {
              if (key === 'logout') logout()
              else if (key === 'info') setInfoOpen(true)
              else if (key === 'password') openPassword()
              else if (key === 'about') setAboutOpen(true)
            },
          }}
        >
          <Button type="text" style={{ color: token.colorText, paddingInline: 8 }}>
            <Space size={6}>
              <span>{displayName}</span>
              <Tag color={me?.super ? 'red' : 'blue'} style={{ marginInlineEnd: 0 }}>
                {roleText}
              </Tag>
            </Space>
          </Button>
        </Dropdown>
      </Header>
      <Layout style={{ flex: 1, minHeight: 0, minWidth: 0 }}>
        {activeItem ? (
          <Sider theme="dark" width={220} className="admin-sider">
            {menuError ? (
              // 菜单拉取失败不再回退静态菜单（会把无权限入口暴露出来），改为提示 + 重试
              <Alert
                type="warning"
                showIcon
                style={{ margin: 12 }}
                message="菜单加载失败"
                description="请检查网络或稍后重试；页面内容仍可通过地址访问（后端会做权限校验）。"
                action={
                  <Button size="small" onClick={reloadMenus} loading={menuLoading}>
                    重试
                  </Button>
                }
              />
            ) : (
              <Menu
                theme="dark"
                mode="inline"
                selectedKeys={[activeItem.path]}
                openKeys={openGroups}
                onOpenChange={(keys) => setOpenGroups(keys.map(String))}
                items={treeItems}
                onClick={(e) => {
                  if (String(e.key).startsWith('/')) navigate(e.key)
                }}
              />
            )}
          </Sider>
        ) : null}
        <Content className="admin-content" style={{ padding: 16, minHeight: 0, minWidth: 0, overflow: 'auto' }}>
          <RequirePerm>
            <Outlet />
          </RequirePerm>
        </Content>
      </Layout>

      <Modal title="用户信息" open={infoOpen} onCancel={() => setInfoOpen(false)} footer={null}>
        <Descriptions column={1} size="small" bordered>
          <Descriptions.Item label="昵称">{me?.nickname || '—'}</Descriptions.Item>
          <Descriptions.Item label="用户 ID">{me?.user_id || '—'}</Descriptions.Item>
          <Descriptions.Item label="角色">
            {me?.super ? <Tag color="red">超级管理员</Tag> : null}
            {me?.roles?.length ? me.roles.map((r) => <Tag key={r.code}>{r.name}</Tag>) : me?.super ? null : '—'}
          </Descriptions.Item>
          <Descriptions.Item label="权限说明">
            {me?.super ? '隐含全部权限' : '按角色权限点与数据范围生效'}
          </Descriptions.Item>
        </Descriptions>
      </Modal>

      <Modal
        title="修改密码"
        open={passwordOpen}
        onCancel={() => {
          setPasswordOpen(false)
          passwordForm.resetFields()
        }}
        onOk={() => passwordForm.submit()}
        confirmLoading={passwordSaving}
        okText="确认修改"
        cancelText="取消"
        destroyOnClose
      >
        <Form form={passwordForm} layout="vertical" onFinish={submitPassword} preserve={false}>
          <Form.Item name="old_password" label="当前密码" rules={[{ required: true, message: '请输入当前密码' }]}>
            <Input.Password autoComplete="current-password" placeholder="请输入当前密码" />
          </Form.Item>
          <Form.Item
            name="new_password"
            label="新密码"
            rules={[
              { required: true, message: '请输入新密码' },
              { min: 8, message: '新密码至少 8 位' },
              { max: 128, message: '新密码过长' },
            ]}
          >
            <Input.Password autoComplete="new-password" placeholder="至少 8 位" />
          </Form.Item>
          <Form.Item
            name="confirm_password"
            label="确认新密码"
            dependencies={['new_password']}
            rules={[
              { required: true, message: '请再次输入新密码' },
              ({ getFieldValue }) => ({
                validator(_, value) {
                  if (!value || getFieldValue('new_password') === value) return Promise.resolve()
                  return Promise.reject(new Error('两次输入的新密码不一致'))
                },
              }),
            ]}
          >
            <Input.Password autoComplete="new-password" placeholder="再次输入新密码" />
          </Form.Item>
        </Form>
      </Modal>

      <Modal title="关于" open={aboutOpen} onCancel={() => setAboutOpen(false)} footer={null}>
        <p style={{ marginTop: 0 }}>猫平方管理平台</p>
        <p>版本：v1.0.0</p>
        <p>© 2026 猫平方</p>
      </Modal>
    </Layout>
  )
}
