// 个人组织归属状态展示：个人组织列表、认证编辑页共用。
export function personalOrgStatusLabel(status: number): string {
  return status === 0 ? '审核中' : status === 1 ? '已认证' : status === 2 ? '未通过' : status === 3 ? '未认证' : '待认证'
}

export function personalOrgColor(status: number): string {
  return status === 1 ? '#1D4ED8' : '#9CA3AF'
}
