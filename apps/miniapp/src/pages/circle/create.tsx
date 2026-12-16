import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import FormField from '../../components/FormField'
import TagPicker from '../../components/TagPicker'
import Uploader from '../../components/Uploader'
import { api } from '../../services/request'
import { requireActionReady } from '../../services/onboardGate'
import { ensureLogin } from '../../services/auth'
import { getToken } from '../../utils/token'

// 建圈：V2.6 两态（小猫 1 个 / 大猫 VIP 5、SVIP 10），无期限；需入驻 + 实名。
export default function CircleCreate() {
  const [name, setName] = useState('')
  const [intro, setIntro] = useState('')
  const [region, setRegion] = useState('')
  const [industry, setIndustry] = useState<string[]>([])
  const [cover, setCover] = useState('')
  const [type, setType] = useState(1)
  const [vip, setVip] = useState(false)
  const [smallCount, setSmallCount] = useState(0)
  const [bigCount, setBigCount] = useState(0)
  const [blocked, setBlocked] = useState('')
  const [checking, setChecking] = useState(true)
  const [saving, setSaving] = useState(false)

  // 进页面先过门槛；不通过直接返回，避免“点稍后还能继续填表单”。
  // 同时预加载已建圈子数量，超限就直接拦在表单外。
  useEffect(() => {
    void (async () => {
      if (!getToken()) {
        void Taro.redirectTo({ url: '/pages/auth/enter' })
        return
      }
      const ready = await requireActionReady('创建圈子')
      if (!ready) {
        void Taro.navigateBack().catch(() => Taro.switchTab({ url: '/pages/home-circle/index' }))
        return
      }
      try {
        const [circles, mem] = await Promise.all([
          api.listCircles().catch(() => ({ items: [] })),
          api.myMembership().catch(() => null),
        ])
        const active = Boolean(mem && mem.active)
        setVip(active)
        const created = (circles.items ?? []).filter((c) => c.my_role === 1)
        const small = created.filter((c) => c.type === 1).length
        const big = created.filter((c) => c.type === 2).length
        setSmallCount(small)
        setBigCount(big)
        const bigLimit = active ? 5 : 0
        if (small >= 1 && big >= bigLimit) {
          setBlocked(
            active
              ? `你已创建 1 个小猫圈，大猫圈也已达上限（${bigLimit} 个），暂时无法再建圈。`
              : '你已创建 1 个小猫圈（上限 1 个）；大猫圈需要 VIP 及以上会员。',
          )
        } else if (small >= 1) {
          setType(2)
        }
      } catch {
        /* 预检失败不阻断，交给提交时的服务端校验 */
      } finally {
        setChecking(false)
      }
    })()
  }, [])

  const showVipGate = () => {
    Taro.showModal({
      title: '大猫圈需要 VIP',
      content: '大猫圈需要 VIP 及以上会员权益；小猫圈可创建 1 个。',
      confirmText: '去开通',
      cancelText: '暂不',
      success: (r) => {
        if (r.confirm) void Taro.navigateTo({ url: '/pages/member/open' })
      },
    })
  }

  const selectType = (next: number) => {
    if (next === 2 && !vip) {
      showVipGate()
      return
    }
    setType(next)
  }

  const submit = async () => {
    if (type === 2 && !vip) {
      showVipGate()
      return
    }
    if (smallCount >= 1 && type === 1) {
      Taro.showToast({ title: '小猫圈只能创建 1 个', icon: 'none' })
      setType(2)
      return
    }
    if (!name.trim()) {
      Taro.showToast({ title: '请填写圈名', icon: 'none' })
      return
    }
    if (!region) {
      Taro.showToast({ title: '请选择区域', icon: 'none' })
      return
    }
    if (industry.length === 0) {
      Taro.showToast({ title: '请选择行业', icon: 'none' })
      return
    }
    setSaving(true)
    try {
      await ensureLogin()
      const c = await api.createCircle({
        name,
        intro,
        type,
        duration_days: 0,
        region_code: region,
        industry_codes: industry,
        cover_file_id: cover || undefined,
      })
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
        Taro.showToast({ title: vip ? '建圈数量已达上限' : '建圈已达上限（小猫圈 1 个）', icon: 'none' })
      } else if (code === 140013) {
        Taro.showModal({
          title: '普通用户建圈限制',
          content: '大猫圈需要 VIP 及以上会员权益；小猫圈 1 个（永久）。',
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

  if (checking) {
    return (
      <View className={`page ${fontClass()}`}>
        <Text className="form-field__label">正在检查建圈资格…</Text>
      </View>
    )
  }

  if (blocked) {
    return (
      <View className={`page ${fontClass()}`}>
        <View className="detail-block">
          <Text className="detail-block__title">暂时无法创建圈子</Text>
          <Text className="detail-block__body">{blocked}</Text>
          {!vip ? (
            <Button className="btn-primary" onClick={() => void Taro.navigateTo({ url: '/pages/member/open' })}>
              去开通会员
            </Button>
          ) : null}
          <Button className="btn-secondary" onClick={() => void Taro.navigateBack()}>
            返回
          </Button>
        </View>
      </View>
    )
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="tabs">
        <Text
          className={type === 1 ? 'tabs__item tabs__item--active' : 'tabs__item'}
          onClick={() => {
            if (smallCount >= 1) {
              Taro.showToast({ title: '小猫圈已达上限（1 个）', icon: 'none' })
              return
            }
            setType(1)
          }}
        >
          小猫圈{smallCount >= 1 ? '（已达上限）' : ''}
        </Text>
        <Text className={type === 2 ? 'tabs__item tabs__item--active' : 'tabs__item'} onClick={() => selectType(2)}>
          大猫圈
        </Text>
      </View>
      <Text className="form-field__hint">
        {type === 1
          ? '小猫圈：1 个（永久）· 10 人 · 不可挂载项目/产品/活动/会议。'
          : '大猫圈：VIP 5 个 / SVIP 10 个 · 50/200 人 · 可挂载内容；当前为' +
            (vip ? `会员（已建 ${bigCount} 个）` : '非会员（需开通 VIP）') + '。'}
      </Text>
      <FormField label="圈名" required value={name} onChange={setName} />
      <FormField label="简介" value={intro} onChange={setIntro} />
      <TagPicker label="区域（必填）" dimension="region" multiple={false} value={region ? [region] : []} onChange={(v) => setRegion(v[0] ?? '')} />
      <TagPicker label="行业（必填）" dimension="industry" value={industry} onChange={setIndustry} />
      <Uploader
        label="圈子封面（选填）"
        max={1}
        value={cover ? [cover] : []}
        onChange={(v) => setCover(v[0] ?? '')}
      />
      <Button className="btn-primary" loading={saving} onClick={() => void submit()}>
        创建圈子
      </Button>
    </View>
  )
}
