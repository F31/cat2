import { call } from './http'

export const rbacApi = {
  rbacPermissions() {
    return call<{ items: Array<{ perm: string; label: string }> }>('GET', '/admin/v1/permissions')
  },
  rbacRoles() {
    return call<{ items: Array<{ code: string; name: string; protected: boolean; builtin: boolean; perms?: string[] }> }>(
      'GET',
      '/admin/v1/roles',
    )
  },
  rbacRolePerms(code: string) {
    return call<{ perms: string[] }>('GET', `/admin/v1/roles/${code}/permissions`)
  },
  rbacSetRolePerms(code: string, perms: string[]) {
    return call<{ ok: boolean }>('PUT', `/admin/v1/roles/${code}/permissions`, { perms })
  },
  rbacCreateRole(code: string, name: string) {
    return call<{ ok: boolean }>('POST', '/admin/v1/roles', { code, name })
  },
  rbacDeleteRole(code: string) {
    return call<{ ok: boolean }>('DELETE', `/admin/v1/roles/${code}`)
  },
  rbacSetRoleScope(code: string, regionCodes: string[], includeSubtree: boolean) {
    return call<{ ok: boolean }>('PUT', `/admin/v1/roles/${code}/scope`, {
      region_codes: regionCodes,
      include_subtree: includeSubtree,
    })
  },
  rbacAdminRoles(userId: string) {
    return call<{ roles: string[]; super: boolean }>('GET', `/admin/v1/admin-users/${userId}/roles`)
  },
  rbacAssignRoles(userId: string, roles: string[]) {
    return call<{ ok: boolean }>('PUT', `/admin/v1/admin-users/${userId}/roles`, { roles })
  },
}
