import { setToken } from '../auth'
import { call } from './http'

export const authApi = {
  // 开发态登录：微信登录适配器以手机号为 code。
  loginPassword(phone: string, password: string) {
    return call<{ user_id: string; tokens: { access_token: string } }>('POST', '/admin/v1/auth/password', {
      phone,
      password,
    }).then((r) => {
      setToken(r.tokens.access_token)
      return r
    })
  },
  changePassword(oldPassword: string, newPassword: string) {
    return call<{ changed: boolean }>('POST', '/admin/v1/auth/password/change', {
      old_password: oldPassword,
      new_password: newPassword,
    })
  },
  resetPasswordCode(phone: string) {
    return call<{ sent: boolean }>('POST', '/admin/v1/auth/password/reset/code', { phone })
  },
  resetPassword(phone: string, code: string, newPassword: string) {
    return call<{ changed: boolean }>('POST', '/admin/v1/auth/password/reset', {
      phone,
      code,
      new_password: newPassword,
    })
  },
  login(phone: string) {
    return call<{ user_id: string; tokens: { access_token: string } }>('POST', '/mp/v1/auth/wechat', {
      code: phone,
      phone_code: phone,
      device: 'admin-web',
    }).then((r) => {
      setToken(r.tokens.access_token)
      return r
    })
  },
}
