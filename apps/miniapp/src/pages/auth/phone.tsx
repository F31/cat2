import { fontClass } from '../../services/font'
import { useEffect, useState } from 'react'
import Taro, { useRouter } from '@tarojs/taro'
import { View, Text, Button, Input } from '@tarojs/components'
import { sendSMSLoginCode, smsConsentLogin } from '../../services/auth'

const CODE_SECONDS = 60

// 手机号验证码注册：与微信一键注册并列的第二条路（同号由服务端归并为同一账号）。
export default function AuthPhone() {
  const router = useRouter()
  const identity: 0 | 1 | 2 = router.params.identity === '2' ? 2 : router.params.identity === '1' ? 1 : 0
  const [phone, setPhone] = useState('')
  const [code, setCode] = useState('')
  const [seconds, setSeconds] = useState(0)
  const [sending, setSending] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (seconds <= 0) return
    const timer = setTimeout(() => setSeconds((s) => s - 1), 1000)
    return () => clearTimeout(timer)
  }, [seconds])

  const validPhone = /^1[3-9]\d{9}$/.test(phone)

  const goGuest = () => {
    void Taro.switchTab({ url: '/pages/discover/index' }).catch(() => {
      void Taro.reLaunch({ url: '/pages/discover/index' })
    })
  }

  const onSend = async () => {
    if (!validPhone) {
      setError('请输入正确的手机号')
      return
    }
    setSending(true)
    setError('')
    try {
      await sendSMSLoginCode(phone)
      setSeconds(CODE_SECONDS)
      Taro.showToast({ title: '验证码已发送', icon: 'none' })
    } catch (e) {
      setError((e as Error).message || '发送失败，请稍后重试')
    } finally {
      setSending(false)
    }
  }

  const onSubmit = async () => {
    if (!validPhone) {
      setError('请输入正确的手机号')
      return
    }
    if (!/^\d{6}$/.test(code)) {
      setError('请输入 6 位验证码')
      return
    }
    setSubmitting(true)
    setError('')
    try {
      const isNew = await smsConsentLogin(phone, code, identity)
      Taro.showToast({ title: isNew ? '注册成功' : '登录成功', icon: 'success', duration: 1200 })
      setTimeout(() => {
        if (isNew) {
          void Taro.redirectTo({ url: '/pages/onboarding/index' })
        } else {
          void Taro.reLaunch({ url: '/pages/discover/index' })
        }
      }, 900)
    } catch (e) {
      setError((e as Error).message || '注册失败，请重试')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <View className={`page auth-enter ${fontClass()}`}>
      <View className="auth-enter__logo">
        <Text className="auth-enter__title">手机号注册</Text>
        <Text className="auth-enter__sub">
          {identity === 2 ? '企业/机构身份' : identity === 1 ? '个人身份' : '身份待选择'} · 与微信一键注册同号合并
        </Text>
      </View>

      <View className="auth-phone__row">
        <Input
          className="auth-phone__input"
          type="number"
          maxlength={11}
          placeholder="请输入手机号"
          value={phone}
          onInput={(e) => setPhone(String(e.detail.value).trim())}
        />
      </View>

      <View className="auth-phone__row">
        <Input
          className="auth-phone__input"
          type="number"
          maxlength={6}
          placeholder="6 位验证码"
          value={code}
          onInput={(e) => setCode(String(e.detail.value).trim())}
        />
        <Button
          className="btn-secondary auth-phone__code-btn"
          size="mini"
          loading={sending}
          disabled={sending || seconds > 0 || !validPhone}
          onClick={() => void onSend()}
        >
          {seconds > 0 ? `${seconds}s 后重发` : '获取验证码'}
        </Button>
      </View>

      {error ? <Text className="auth-phone__error">{error}</Text> : null}
      <Text className="auth-phone__hint">
        短信仅用于注册与账号找回；验证码 5 分钟内有效。继续即表示同意《用户服务协议》与《隐私政策》。
      </Text>

      <Button
        className="btn-primary auth-enter__btn"
        loading={submitting}
        disabled={submitting}
        onClick={() => void onSubmit()}
      >
        注册并登录
      </Button>

      <Text className="auth-phone__switch" onClick={() => Taro.navigateBack()}>
        改用微信手机号一键注册
      </Text>
      <Text className="auth-enter__skip auth-phone__skip" onClick={goGuest}>
        跳过，先逛逛
      </Text>
    </View>
  )
}
