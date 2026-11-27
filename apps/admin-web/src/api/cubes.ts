import { call } from './http'

export interface AdminCube {
  id: string
  name: string
  leader_id: string
  honey_id: string
  plan_level: number
  plan_expire_at?: string
  status: number
  member_count: number
  region_code?: string
  project_count?: number
  created_at?: string
}

export interface AdminCubeProject {
  id: string
  cube_id: string
  type: number
  name: string
  progress: number
  status: number
  leader_id: string
  todo_count?: number
  created_at?: string
  platform_status?: number
}

export const cubesApi = {
  cubes(q?: string) {
    const qs = new URLSearchParams()
    if (q) qs.set('q', q)
    qs.set('limit', '100')
    return call<{ items: AdminCube[] }>('GET', `/admin/v1/cubes?${qs.toString()}`)
  },
  cubeDetail(id: string) {
    return call<{
      cube: AdminCube & {
        org_id?: string
        industry_codes?: string[]
        chain_stage?: string
        direction?: string
        resources?: string
        strength?: string
        cooperation?: string
      }
      members: Array<{ user_id: string; nickname: string; role: number; status: number; joined_at: number }>
      projects: AdminCubeProject[]
    }>('GET', `/admin/v1/cubes/${id}`)
  },
  cubeProjects(id: string) {
    return call<{ items: AdminCubeProject[] }>('GET', `/admin/v1/cubes/${id}/projects`)
  },
  cubeRemoveMember(id: string, uid: string, reason: string) {
    return call<{ removed: boolean }>('POST', `/admin/v1/cubes/${id}/members/${uid}/remove`, { reason })
  },
  cubeSetLeader(id: string, uid: string) {
    return call<{ updated: boolean }>('POST', `/admin/v1/cubes/${id}/leader`, { user_id: uid })
  },
  cubeSetHoney(id: string, uid: string) {
    return call<{ updated: boolean }>('POST', `/admin/v1/cubes/${id}/honey`, { user_id: uid })
  },
  cubeChats(id: string) {
    return call<{
      items: Array<{
        session_id: string
        biz_ref: string
        title: string
        messages: Array<{ id: string; seq: number; sender_id: string; sender_name: string; msg_type: number; content: string; created_at: number }>
      }>
    }>('GET', `/admin/v1/cubes/${id}/chats`)
  },
  adminCubeStatus(id: string, action: 'ban' | 'dissolve', reason: string) {
    return call<{ cube_id: string; status: number }>('POST', `/admin/v1/cubes/${id}/${action}`, { reason })
  },
}
