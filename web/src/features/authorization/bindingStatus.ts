import type { Binding, Role } from '../../api/generated'

export function bindingStatus(b: Binding, role: Role | undefined, enabled: boolean | undefined, now: number) {
  if (b.revoked) return '已撤回'
  if (b.endsAt && b.endsAt <= now) return '已过期'
  if (b.startsAt > now) return '待生效'
  if (role?.state !== 'active') return '角色停用'
  return enabled === false ? '成员禁用' : '授权中'
}
