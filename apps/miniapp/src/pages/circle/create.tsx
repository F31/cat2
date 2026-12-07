import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import FormField from '../../components/FormField'
import TagPicker from '../../components/TagPicker'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import { getToken } from '../../utils/token'

const DURATIONS = [7, 30, 90, 180]

// 建圈：常设/临时（临时时长选定不可改，默认 30 天）；已实名门槛。
export default function CircleCreate() {
  useEffect(() => {
    if (!getToken()) {
      void Taro.redirectTo({ url: '/pages/auth/enter' })
    }
  }, [])
  const [name, setName] = useState('')
  const [intro, setIntro] = useState('')
  const [region, setRegion] = useState('')
  const [type, setType] = useState(2)
  const [days, setDays] = useState(30)
  const [vip, setVip] = useState(false)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!getToken()) return
    void api
      .myMembership()
      .then((r) => setVip(Boolean(r.active)))
      .catch(() => undefined)
  }, [])

  // 进页面先判实名：未实名不要先让人填一整页资料（与发布内容页保持同一体验）。
  useEffect(() => {
    if (!getToken()) return
    let alive = true
    void api
      .myCerts()
      .then((res) => {
        if (!alive) return
        const realnamePassed = (res.items ?? []).some((c) => c.cert_type === 1 && c.status === 1)
        if (realnamePassed) return
        void Taro.showModal({
          title: '请先完成实名认证',
          content: '创建圈子需要先完成实名认证，认证后即可正常创建圈子并参与互动。',
          confirmText: '去认证',
          cancelText: '稍后',
          success: (r) => {
            if (r.confirm) void Taro.navigateTo({ url: '/pages/verify/index' })
            else void Taro.navigateBack().catch(() => undefined)
          },
        })
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [])

  const submit = async () => {
    if (!name.trim()) {
      Taro.showToast({ title: '请填写圈名', icon: 'none' })
      return
    }
    setSaving(true)
    try {
      await ensureLogin()
      const c = await api.createCircle({ name, intro, region_code: region || undefined, type, duration_days: days })
      Taro.showToast({ title: '创建成功', icon: 'success' })
      setTimeout(() => Taro.redirectTo({ url: `/pages/circle/detail?id=${c.id}` }), 600)
    } catch (e) {
      const code = e && typeof e === 'object' && 'code' in e ? (e as { code: number }).code : 0
      const msg = e instanceof Error ? e.message : ''
      if (code === 140003) {
        Taro.showModal({
          title: '请先完成实名认证',
          content: '创建圈子需要先完成实名认证。认证后可正常创建圈子并参与圈子互动。',
          confirmText: '去认证',
          cancelText: '稍后',
          success: (r) => {
            if (r.confirm) void Taro.navigateTo({ url: '/pages/verify/index' })
          },
        })
      } else if (code === 140005) {
        Taro.showToast({ title: vip ? '建圈数量已达上限' : '建圈已达上限（1/日、最多 3 个）', icon: 'none' })
      } else if (code === 140013) {
        Taro.showModal({
          title: '普通用户建圈限制',
          content: '普通用户仅支持创建 30 天内的临时圈。开通 VIP 可创建常设圈、90/180 天圈子，并获得更多建圈额度。',
          confirmText: '去开通',
          cancelText: '稍后',
          success: (r) => {
            if (r.confirm) void Taro.navigateTo({ url: '/pages/member/open' })
          },
        })
      } else {
        Taro.showToast({ title: msg || '创建失败', icon: 'none' })
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="tabs">
        <Text className={type === 2 ? 'tabs__item tabs__item--active' : 'tabs__item'} onClick={() => setType(2)}>
          临时圈
        </Text>
        {vip ? (
          <Text className={type === 1 ? 'tabs__item tabs__item--active' : 'tabs__item'} onClick={() => setType(1)}>
            常设圈
          </Text>
        ) : null}
      </View>
      {type === 2 ? (
        <View className="tabs">
          {(vip ? DURATIONS : [7, 30]).map((d) => (
            <Text key={d} className={days === d ? 'tabs__item tabs__item--active' : 'tabs__item'} onClick={() => setDays(d)}>
              {d} 天
            </Text>
          ))}
        </View>
      ) : null}
      <Text className="form-field__hint">
        {vip
          ? '会员可创建常设圈、90/180 天临时圈；建圈额度按等级提升（VIP 3/日·5 个，SVIP 5/日·10 个，企业版 10/日·20 个）。'
          : '普通用户仅支持 30 天内临时圈（1/日、最多 3 个）；开通 VIP 可创建常设圈和更长周期圈子。'}
      </Text>
      <FormField label="圈名" required value={name} onChange={setName} />
      <FormField label="简介" value={intro} onChange={setIntro} />
      <TagPicker label="区域" dimension="region" multiple={false} value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
      <Button className="btn-primary" loading={saving} onClick={() => void submit()}>
        创建圈子
      </Button>
    </View>
  )
}
