import type { PermissionTarget } from '../../api/generated'
import { moduleName } from '../account/moduleGuide'
import { delegation } from './delegation'
import { covers } from './GrantPeriod'
import type { Directory } from './shared'
import { scopeKey } from './scopeLabels'

type Match = { choices: PermissionTarget[]; summary: string }

export function groupEligibility(data: Directory, member: string, end: number) {
  const byId = new Map(data.permissions.map(p => [p.id, p]))
  const byModule = new Map<string, Map<string, PermissionTarget>>()
  for (const target of data.targets) {
    if (Object.values(target.scope).some(v => !v || v === '*')) continue
    let scopes = byModule.get(target.module)
    if (!scopes) byModule.set(target.module, scopes = new Map())
    scopes.set(scopeKey(target.scope), target)
  }

  // A permission with a space-wide prerequisite cannot be placed in a group.
  const permissions = data.permissions.filter(p => {
    const required = new Set([p.id])
    for (const id of required) {
      const point = byId.get(id)
      if (point?.scope !== 'object') return false
      for (const dep of point.requires) required.add(dep)
    }
    return true
  })

  function check(ids: string[]): Match {
    const blocked = (summary: string): Match => ({ choices: [], summary })
    if (!ids.length) return blocked('请选择资源权限。')
    const modules = new Set<string>()
    for (const id of ids) {
      const p = byId.get(id)
      if (!p || p.scope !== 'object') return blocked('授权组只接受当前安装提供的资源权限。')
      const owner = id.split('.')[0]!
      modules.add(owner)
      if (!p.enabled) return blocked('模块未启用，请联系管理员启用' + moduleName(owner) + '。')
      if (!p.assignable) return blocked('本人委派上限不足。' + p.label + ' · ' + delegation(p))
      if (p.requires.some(dep => !ids.includes(dep))) return blocked('请先补齐所选资源权限的前置权限。')
    }
    const providers = [...modules].map(m => byModule.get(m))
    if (providers.some(p => !p?.size)) return blocked('没有可选的具体资源，请先登记对应资源或核对委派范围。')
    const common = [...providers[0]!.entries()].filter(([key]) => providers.every(p => p!.has(key)))
    if (!common.length) return blocked('跨模块权限没有共同范围，请按业务对象拆分角色。')
    const matching = common.filter(([, t]) => ids.every(id => covers(data, member, id, t.scope, end)))
    if (!matching.length) return blocked('委派上限无法同时覆盖范围和有效期，请调整结束时间或申请相应上限。')

    // A delegation ceiling alone grants no right to read names or totals.
    // Only count a fully labelled set, never infer labels across providers.
    const choices = matching.map(([, t]) => data.scopeLabels.subject(t.scope, ids) ?? { ...t, name: undefined })
    return { choices, summary: choices.every(t => t.name)
      ? '匹配 ' + choices.length + ' 个具体资源' : '可按范围编号核对，未公开资源总数。' }
  }

  const roles = data.roles.filter(r => r.state === 'active' && r.permissions.length && r.builtin !== 'installation_root' &&
    r.permissions.every(id => byId.get(id)?.scope === 'object')).map(role => ({ role, ...check(role.permissions) }))
  return { permissions, roles, check }
}
