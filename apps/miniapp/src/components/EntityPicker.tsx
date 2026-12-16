import { useState } from 'react'
import { View, Text, Input, Button } from '@tarojs/components'
import type { DiscoveryCard } from '@catcube/api-client'
import { api } from '../services/request'

interface Props {
  kind: 'user' | 'org'
  label: string
  value: string
  valueName?: string
  required?: boolean
  /** 预填搜索关键词（从名片页进入时带出待认证组织名） */
  initialKeyword?: string
  /** 只搜索已入驻且通过企业/机构认证的组织（个人组织认证目标） */
  eligibleOrgOnly?: boolean
  onChange: (id: string, name: string) => void
}

// 按名称搜索用户/组织后选择，避免让用户手填账号 ID。
export default function EntityPicker({ kind, label, value, valueName, required, initialKeyword, eligibleOrgOnly, onChange }: Props) {
  const [open, setOpen] = useState(false)
  const [keyword, setKeyword] = useState('')
  const [items, setItems] = useState<DiscoveryCard[]>([])
  const [loading, setLoading] = useState(false)

  const search = async () => {
    if (!keyword.trim()) return
    setLoading(true)
    try {
      const res = await api.search({ q: keyword.trim(), type: kind, limit: 10, eligible: eligibleOrgOnly && kind === 'org' ? 1 : undefined })
      setItems((res.items ?? []).filter((x) => x.type === kind))
    } catch {
      setItems([])
    } finally {
      setLoading(false)
    }
  }

  const select = (item: DiscoveryCard) => {
    const id = item.ref.split(':').pop() ?? ''
    onChange(id, item.title || id)
    setOpen(false)
    setKeyword('')
    setItems([])
  }

  return (
    <View className="form-field">
      <View className="form-field__head">
        <Text className="form-field__label">
          {label}
          {required ? <Text className="form-field__req">*</Text> : null}
        </Text>
      </View>
      <View
        className="org-picker"
        onClick={() => {
          setKeyword(initialKeyword || valueName || value || '')
          setOpen(true)
        }}
      >
        <Text>{value ? valueName || value : valueName || `搜索并选择${kind === 'user' ? '用户' : '组织'}`}</Text>
        <Text className="org-picker__arrow">›</Text>
      </View>
      {open ? (
        <View className="auth-mask">
          <View className="auth-modal entity-picker">
            <Text className="auth-modal__title">选择{kind === 'user' ? '用户' : '组织'}</Text>
            <View className="entity-picker__search">
              <Input
                className="search-row__input"
                value={keyword}
                placeholder={`输入${kind === 'user' ? '姓名' : '组织名称'}搜索`}
                onInput={(e) => setKeyword(e.detail.value)}
                onConfirm={() => void search()}
              />
              <Button className="btn-secondary" size="mini" loading={loading} onClick={() => void search()}>
                搜索
              </Button>
            </View>
            <View className="entity-picker__list">
              {items.map((item) => (
                <View key={item.ref} className="entity-picker__item" onClick={() => select(item)}>
                  <Text>{item.title || item.ref}</Text>
                  <Text className="row-tag">{item.type === 'org' ? '组织' : '用户'}</Text>
                </View>
              ))}
              {!loading && items.length === 0 ? (
                <Text className="form-field__label">没有匹配结果，可换关键词重试</Text>
              ) : null}
            </View>
            <View className="auth-modal__actions">
              <Button className="btn-secondary auth-modal__btn" onClick={() => setOpen(false)}>
                取消
              </Button>
            </View>
          </View>
        </View>
      ) : null}
    </View>
  )
}
