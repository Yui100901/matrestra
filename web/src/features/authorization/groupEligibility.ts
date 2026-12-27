import type { PermissionTarget, Scope } from '../../api/generated'
import { scopeBasis } from './accessObjects'
import { moduleName } from '../account/moduleGuide'
import { delegation } from './delegation'
import { covers } from './GrantPeriod'
import type { Directory } from './shared'
import { dimensions, scopeKey } from './scopeLabels'

type Match = { choices: PermissionTarget[]; summary: string }
// The draft may outlive read access. Keep the original coordinates and
// revision, never the display name or a provider's cached result.
export type DeviceRef = Pick<PermissionTarget, 'scope' | 'id' | 'revision'>

export function groupEligibility(data: Directory, member: string, end: number, selected?: DeviceRef) {
  const byId = new Map(data.permissions.map(p => [p.id, p]))
  const byModule = new Map<string, Map<string, PermissionTarget>>()
  const named = new Map<string, PermissionTarget | null>()
  const byScope = new Map<string, PermissionTarget[]>()
  for (const target of data.targets) {
    const { scope, id, name } = target
    if (dimensions.some(([key]) => !scope[key] || scope[key] === '*')) continue
    let scopes = byModule.get(target.module)
    if (!scopes) byModule.set(target.module, scopes = new Map())
    const key = scopeKey(scope)
    scopes.set(key, target)
    const providers = byScope.get(key) ?? []
    providers.push(target)
    byScope.set(key, providers)
    if (!name || scope.project !== 'inventory' || scope.environment !== 'device' ||
        scope.node !== id || scope.object !== id) continue
    const prior = named.get(key)
    if (prior === undefined) named.set(key, target)
    else if (prior && (prior.revision !== target.revision || prior.name !== name)) named.set(key, null)
  }
  // A tuple can be reused by a different revision. Keep only IDs and
  // revisions for the role's providers, so labels alone never invalidate it.
  function basis(scope: Scope, ids: string[]) {
    const providers = byScope.get(scopeKey(scope)) ?? []
    return scopeBasis(providers.filter(t => ids.some(id => id.startsWith(t.module + '.'))), scope)
  }
  const devices = [...named.values()].filter(t => t !== null)
  const current = selected && named.get(scopeKey(selected.scope))
  const device = current && current.id === selected?.id && current.revision === selected.revision ? current : undefined

  // A permission with a space-wide prerequisite cannot be placed in a group.
  function requirements(id: string) {
    const required = new Set([id])
    for (const key of required) {
      const point = byId.get(key)
      if (point?.scope !== 'object') return
      for (const dep of point.requires) required.add(dep)
    }
    return [...required]
  }

  function check(ids: string[]): Match {
    const blocked = (summary: string): Match => ({ choices: [], summary })
    if (!ids.length) return blocked('请选择资源权限。')
    if (selected && !device) return blocked('设备已变化或不可用，请重新选择。')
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
    const deadline = '委派上限无法同时覆盖范围和有效期，请调整结束时间或申请相应上限。'
    if (device) {
      // A name from one provider never proves another provider can label
      // the same target. Every point must cover this exact device and term.
      const key = scopeKey(device.scope)
      for (const provider of providers) {
        const t = provider?.get(key)
        if (!t?.name || t.id !== device.id || t.revision !== device.revision || t.name !== device.name)
          return blocked('这些权限在所选设备上没有共同范围，请核对模块和委派范围。')
      }
      if (!ids.every(id => covers(data, member, id, device.scope, end))) return blocked(deadline)
      return { choices: [device], summary: '所选权限均覆盖此设备和有效期。' }
    }
    if (providers.some(p => !p?.size)) return blocked('没有可选的具体资源，请先登记对应资源或核对委派范围。')
    const common = [...providers[0]!.entries()].filter(([key]) => providers.every(p => p!.has(key)))
    if (!common.length) return blocked('跨模块权限没有共同范围，请按业务对象拆分角色。')
    const matching = common.filter(([, t]) => ids.every(id => covers(data, member, id, t.scope, end)))
    if (!matching.length) return blocked(deadline)

    // A delegation ceiling alone grants no right to read names or totals.
    // Only count a fully labelled set, never infer labels across providers.
    const choices = matching.map(([, t]) => data.scopeLabels.subject(t.scope, ids) ?? { ...t, name: undefined })
    return { choices, summary: choices.every(t => t.name)
      ? '匹配 ' + choices.length + ' 个具体资源' : '可按范围编号核对，未公开资源总数。' }
  }

  const resources = data.permissions.filter(p => requirements(p.id))
  const permissions = selected ? resources.filter(p => check(requirements(p.id)!).choices.length) : resources
  const roles = data.roles.filter(r => r.state === 'active' && r.permissions.length && r.builtin !== 'installation_root' &&
    r.permissions.every(id => byId.get(id)?.scope === 'object')).map(role => ({ role, ...check(role.permissions) }))
  return { devices, device, resources, permissions, roles, check, basis }
}
