import type { AvailablePermission } from '../../api/generated'

const reasons: Record<string, string> = {
  missing: '未取得此版本的委派上限', revoked: '委派上限已撤销', future: '委派尚未生效', expired: '委派已过期',
  limited: '仅可在委派范围和有效期内授权', current: '具备此版本的委派资格',
}

export function delegation(p: AvailablePermission, checkModule = true) {
  if (checkModule && !p.enabled) return '模块已停用'
  if (p.delegation === 'version') return '上限为 v' + p.limitVersion + '，当前需要 v' + p.version
  if (p.blockedBy?.length && ['current', 'limited'].includes(p.delegation)) return '前置权限不可委派 · ' + p.blockedBy.join('、')
  return reasons[p.delegation] ?? '委派资格待核实'
}

export const holds = (p?: AvailablePermission) => !!p && ['current', 'limited'].includes(p.delegation)
