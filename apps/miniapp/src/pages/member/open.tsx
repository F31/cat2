import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro from '@tarojs/taro'
import { View, Text, Button, Input } from '@tarojs/components'
import type { MembershipQuote } from '@catcube/api-client'
import { fenToYuan } from '@catcube/utils'
import { api } from '../../services/request'
import { ensureLogin } from '../../services/auth'
import PayButton from '../../components/PayButton'

const YEARS = [1, 3, 5]

// 会员开通页：年限选择 + 自定义年限 + 原价与折后价同显 + 协议 + 支付前明示「开通后不支持退款」。
export default function MemberOpen() {
  const [level, setLevel] = useState(1)
  const [years, setYears] = useState(1)
  const [customYear, setCustomYear] = useState(false)
  const [customYears, setCustomYears] = useState('2')
  const [quote, setQuote] = useState<MembershipQuote | null>(null)
  const [agreed, setAgreed] = useState(false)
  const [isOrg, setIsOrg] = useState(false)
  const [opening, setOpening] = useState(false)

  const yearValue = customYear ? Math.min(10, Math.max(1, Number(customYears) || 1)) : years

  useEffect(() => {
    void (async () => {
      try {
        await ensureLogin()
        const card = await api.getMyCard()
        setIsOrg(card.identity_type === 2)
      } catch {
        /* 未登录/无名片时不阻断 */
      }
    })()
  }, [])

  useEffect(() => {
    void (async () => {
      try {
        setQuote(await api.membershipQuote(level, yearValue))
      } catch {
        setQuote(null)
      }
    })()
  }, [level, yearValue])

  const openTest = async () => {
    if (!agreed || opening) return
    setOpening(true)
    try {
      const r = await api.openMembership(level, yearValue)
      if (!r.test_mode) {
        Taro.showToast({ title: '当前不是测试模式，请重新进入', icon: 'none' })
        return
      }
      await Taro.showModal({
        title: '测试模式',
        content: '会员已自动开通成功，未发起真实支付。',
        showCancel: false,
        confirmText: '知道了',
      })
      Taro.navigateBack()
    } catch (e) {
      const msg = e instanceof Error ? e.message : ''
      // V2.6：开通会员要求「已入驻 + 已实名」，按缺哪项引导
      if (msg.includes('入驻')) {
        Taro.showToast({ title: '请先完成身份核验', icon: 'none' })
        void Taro.navigateTo({ url: '/pages/onboarding/index' })
        return
      }
      if (msg.includes('实名')) {
        Taro.showToast({ title: '请先完成实名认证', icon: 'none' })
        void Taro.navigateTo({ url: '/pages/verify/person' })
        return
      }
      Taro.showToast({ title: '开通失败，请重试', icon: 'none' })
    } finally {
      setOpening(false)
    }
  }

  return (
    <View className={`page ${fontClass()}`}>
      <View className="section-title">选择会员等级</View>
      <View className="plan-grid">
        <View className={`plan-card ${level === 1 ? 'plan-card--active' : ''}`} onClick={() => setLevel(1)}>
          <Text className="plan-card__name">VIP 会员</Text>
          <Text className="plan-card__desc">查看联系方式 10 次/日，发起单聊 5 个/日，发布 20 条/日</Text>
          <Text className="plan-card__tag">{level === 1 ? '当前选择' : '¥799/年'}</Text>
        </View>
        <View className={`plan-card ${level === 2 ? 'plan-card--active' : ''}`} onClick={() => setLevel(2)}>
          <Text className="plan-card__name">SVIP 会员</Text>
          <Text className="plan-card__desc">查看联系方式与单聊不限，发布 100 条/日，圈子/猫立方额度更高</Text>
          <Text className="plan-card__tag">{level === 2 ? '当前选择' : '¥1,999/年'}</Text>
        </View>
      </View>

      <View className="level-row">
        {YEARS.map((y) => (
          <Text key={y} className={!customYear && y === years ? 'chip chip--active' : 'chip'} onClick={() => { setCustomYear(false); setYears(y) }}>
            {y} 年
          </Text>
        ))}
        <Text className={customYear ? 'chip chip--active' : 'chip'} onClick={() => setCustomYear(true)}>
          自定义
        </Text>
      </View>
      {customYear ? (
        <View className="search-row">
          <Input
            className="search-row__input"
            type="number"
            value={customYears}
            placeholder="1–10 年"
            onInput={(e) => setCustomYears(e.detail.value)}
          />
          <Text className="form-field__label">年，按 {yearValue} 年计价</Text>
        </View>
      ) : null}

      {quote ? (
        <View className="price">
          <Text className="price__total">¥{fenToYuan(quote.total_fen)}</Text>
          {quote.discount_rate < 10000 ? (
            <Text className="price__original">原价 ¥{fenToYuan(quote.original_fen)}</Text>
          ) : null}
          <Text className="price__note">开通后不支持退款</Text>
        </View>
      ) : null}

      <View className="section-title">会员权益</View>
      <View className="detail-block">
        <View className="menu__row">
          <Text className="detail-block__title">查看联系方式</Text>
          <Text className="row-tag">会员</Text>
        </View>
        <Text className="detail-block__body">查看名片与内容发布者的联系电话，直接沟通合作。</Text>
      </View>
      <View className="detail-block">
        <Text className="detail-block__title">查看核心优势</Text>
        <Text className="detail-block__body">解锁项目、产品的核心优势与关键信息。</Text>
      </View>
      <View className="detail-block">
        <Text className="detail-block__title">发起单聊</Text>
        <Text className="detail-block__body">与广场上的会员直接发起一对一沟通。</Text>
      </View>

      <View className="agreement" onClick={() => setAgreed(!agreed)}>
        <Text className={agreed ? 'checkbox checkbox--on' : 'checkbox'}>{agreed ? '✓' : ''}</Text>
        <Text className="agreement__text">我已阅读并同意《会员服务协议》</Text>
      </View>

      {quote?.test_mode ? (
        <Button
          className="btn-primary"
          loading={opening}
          disabled={!agreed || opening}
          onClick={() => void openTest()}
        >
          立即开通（测试模式）
        </Button>
      ) : (
        <>
          {quote?.pay_enabled === false ? (
            <Text className="price__note">
              支付渠道暂未开通，暂不能在线开通；请联系平台管理员在后台「会员管理 → 人工调整」开通。
            </Text>
          ) : null}
          <PayButton
            label="立即开通"
            disabled={!agreed || quote?.pay_enabled === false}
            createOrder={async () => (await api.openMembership(level, yearValue)).order_id}
            onError={(e) => {
              // 120003：企业版仅已认证企业可开通 → 引导实名/企业认证。
              if (e && typeof e === 'object' && 'code' in e && (e as { code: number }).code === 120003) {
                Taro.showToast({ title: '企业版需先完成企业认证', icon: 'none' })
                void Taro.navigateTo({ url: '/pages/verify/index' })
                return
              }
              const msg = e instanceof Error ? e.message : ''
              Taro.showToast({ title: msg || '开通失败，请重试', icon: 'none' })
            }}
          />
        </>
      )}
      {quote?.test_mode ? (
        <Text className="price__note">当前为测试模式：点击后直接开通会员，不发起支付。</Text>
      ) : null}
      {!agreed ? <Text className="price__note">请先勾选并同意《会员服务协议》</Text> : null}
    </View>
  )
}
