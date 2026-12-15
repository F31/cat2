import { useState } from 'react'
import Taro, { useUnload } from '@tarojs/taro'
import { View, Text, Button } from '@tarojs/components'
import { consentLogin } from '../../services/auth'
import { getToken } from '../../utils/token'
import { markAuthBack } from '../../utils/authBack'

let statusBarHeight = 20
try {
  statusBarHeight = Taro.getSystemInfoSync().statusBarHeight ?? 20
} catch {
  /* 开发工具兜底 */
}

// 登录引导页：协议勾选 → 注册确认弹窗 → 微信手机号授权登录；注册成功后再选择入驻身份。
export default function AuthEnter() {
  const [agreed, setAgreed] = useState(false)
  // 注册阶段不预设身份，由入驻页选择并锁定
  const identity = 0 as const
  const [confirming, setConfirming] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [phoneBusy, setPhoneBusy] = useState(false)

  useUnload(() => {
    if (getToken()) return
    const pages = Taro.getCurrentPages()
    const prev = pages.length > 1 ? pages[pages.length - 2] : null
    const protectedTabs = ['pages/mine/index', 'pages/home-cube/index', 'pages/messages/index']
    if (prev && protectedTabs.includes(prev.route ?? '')) {
      markAuthBack()
      // 手势返回 / 返回键：登录页关闭后统一回广场，避免停留在受保护 Tab。
      setTimeout(() => {
        void Taro.switchTab({ url: '/pages/discover/index' }).catch(() => undefined)
      }, 0)
    }
  })

  const showAgreement = (type: 'terms' | 'privacy') => {
    void Taro.navigateTo({ url: `/pages/settings/agreement?type=${type}` })
  }

  const tapLogin = () => {
    if (!agreed) {
      Taro.showToast({ title: '请先阅读并同意协议', icon: 'none' })
      return
    }
    setConfirming(true)
  }

  // 手机号快速验证：e.detail.code 传给后端换手机号；拒绝授权则引导改用短信验证码。
  const onPhoneNumber = (e: { detail: { code?: string; errMsg?: string } }) => {
    const phoneCode = e.detail.code
    if (!phoneCode) {
      setPhoneBusy(false)
      const tooOften = (e.detail.errMsg ?? '').includes('frequently')
      if (tooOften) {
        Taro.showToast({ title: '请求过于频繁，请稍后再试', icon: 'none' })
        return
      }
      Taro.showModal({
        title: '未获取到手机号',
        content: '可以改用手机号 + 短信验证码完成注册，同样享受完整功能。',
        confirmText: '用验证码注册',
        cancelText: '再试一次',
        success: (r) => {
          if (r.confirm) goSMSRegister()
        },
      })
      return
    }
    void doLogin(phoneCode)
  }

  // goSMSRegister 跳转短信验证码注册，保留已选身份。
  const goSMSRegister = () => {
    setConfirming(false)
    void Taro.navigateTo({ url: `/pages/auth/phone?identity=${identity}` })
  }

  const doLogin = async (phoneCode?: string) => {
    setSubmitting(true)
    let ok = false
    let isNew = false
    try {
      isNew = await consentLogin(identity, phoneCode)
      ok = true
    } catch {
      // 失败：先关掉「确认注册信息」，再引导短信注册，避免弹窗叠弹窗/关不掉
      setConfirming(false)
      if (phoneCode) {
        Taro.showModal({
          title: '手机号验证未通过',
          content: '微信手机号获取失败，可改用「手机号 + 短信验证码」完成注册。',
          confirmText: '用验证码注册',
          cancelText: '取消',
          success: (r) => {
            if (r.confirm) goSMSRegister()
          },
        })
      } else {
        Taro.showToast({ title: '登录失败，请重试', icon: 'none' })
      }
    } finally {
      setSubmitting(false)
      setPhoneBusy(false)
    }
    if (!ok) return
    // 成功：明确提示注册/登录成功，再关闭页面进入首页
    setConfirming(false)
    Taro.showToast({ title: isNew ? '注册成功' : '登录成功', icon: 'success', duration: 1200 })
    await new Promise((r) => setTimeout(r, 900))
    if (isNew) {
      // 新用户直接进入入驻页主动选择个人/组织；不在这里预置身份
      await Taro.redirectTo({ url: '/pages/onboarding/index' }).catch(() => undefined)
      return
    }
    try {
      await Taro.switchTab({ url: '/pages/discover/index' })
    } catch {
      await Taro.reLaunch({ url: '/pages/discover/index' }).catch(() => undefined)
    }
  }

  const goGuest = () => {
    void Taro.switchTab({ url: '/pages/discover/index' }).catch(() => {
      void Taro.reLaunch({ url: '/pages/discover/index' })
    })
  }

  const goBack = () => {
    const pages = Taro.getCurrentPages()
    const prev = pages.length > 1 ? pages[pages.length - 2] : null
    const protectedTabs = ['pages/mine/index', 'pages/home-cube/index', 'pages/messages/index']
    // 受保护 Tab 会把登录页再次弹回来，返回时直接回广场，避免“返回又进登录页”。
    if (prev && protectedTabs.includes(prev.route ?? '')) {
      goGuest()
      return
    }
    if (pages.length > 1) {
      void Taro.navigateBack()
    } else {
      goGuest()
    }
  }

  return (
    <View className="auth-enter" style={{ paddingTop: `${statusBarHeight + 10}px` }}>
      <View className="auth-enter__topbar">
        <Text className="auth-enter__back" onClick={goBack}>‹ 返回</Text>
        <Text className="auth-enter__skip" onClick={goGuest}>跳过，去逛逛</Text>
      </View>
      <View className="auth-enter__logo">
        <Text className="auth-enter__title">猫平方</Text>
        <Text className="auth-enter__sub">六方合作服务平台 · 找对人，办成事</Text>
      </View>

      <View className="auth-enter__tiers">
        <Text className="auth-enter__tiers-title">不同身份的可见范围</Text>
        <View className="auth-enter__tier">
          <Text className="auth-enter__tier-name">游客</Text>
          <Text className="auth-enter__tier-desc">浏览项目、产品、活动、会议基本信息</Text>
        </View>
        <View className="auth-enter__tier">
          <Text className="auth-enter__tier-name">注册用户</Text>
          <Text className="auth-enter__tier-desc">发布内容、管理名片、参与互动</Text>
        </View>
        <View className="auth-enter__tier">
          <Text className="auth-enter__tier-name">实名 / 认证</Text>
          <Text className="auth-enter__tier-desc">解锁实名、企业、机构认证标识</Text>
        </View>
        <View className="auth-enter__tier">
          <Text className="auth-enter__tier-name">付费会员</Text>
          <Text className="auth-enter__tier-desc">查看联系方式与合作资源</Text>
        </View>
      </View>

      <View className="agreement">
        <Text className={`checkbox ${agreed ? 'checkbox--on' : ''}`} onClick={() => setAgreed(!agreed)}>
          {agreed ? '✓' : ''}
        </Text>
        <Text className="agreement__text">
          已阅读并同意
          <Text className="auth-enter__link" onClick={() => showAgreement('terms')}>
            《用户服务协议》
          </Text>
          与
          <Text className="auth-enter__link" onClick={() => showAgreement('privacy')}>
            《隐私政策》
          </Text>
        </Text>
      </View>

      <Button className="btn-primary auth-enter__btn" onClick={() => tapLogin()}>
        微信授权登录
      </Button>
      <Text className="auth-phone__switch" onClick={goSMSRegister}>
        使用手机号 + 短信验证码注册
      </Text>

      {confirming ? (
        <View className="auth-mask">
          <View className="auth-modal">
            <Text className="auth-modal__title">确认注册信息</Text>
            <Text className="auth-modal__row">注册成功后选择个人 / 组织入驻身份</Text>
            <Text className="auth-modal__row">注册即视为同意《用户服务协议》与《隐私政策》</Text>
            <View className="auth-modal__actions">
              <Button className="btn-secondary auth-modal__btn" onClick={() => setConfirming(false)}>
                再想想
              </Button>
              <Button
                className="btn-primary auth-modal__btn"
                openType="getPhoneNumber"
                onGetPhoneNumber={onPhoneNumber}
                loading={submitting || phoneBusy}
                disabled={submitting || phoneBusy}
                onClick={() => setPhoneBusy(true)}
              >
                确认并登录
              </Button>
            </View>
          </View>
        </View>
      ) : null}
    </View>
  )
}
