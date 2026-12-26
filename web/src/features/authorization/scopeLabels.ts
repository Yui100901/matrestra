import type { PermissionTarget, Scope } from '../../api/generated.ts'
import { shortID } from '../../patterns/identifier.ts'
import { nameTerms } from '../../patterns/search.ts'

export const dimensions = [['project', '项目'], ['environment', '环境'], ['node', '节点'], ['object', '资源']] as const
export const emptyScope: Scope = { project: '', environment: '', node: '', object: '' }
const parts = (sc: Scope) => dimensions.map(([key]) => sc[key])
export const scopeKey = (sc: Scope) => JSON.stringify(parts(sc))
export const scopeName = (sc: Scope) => parts(sc).every(v => v === '*') ? '全空间' : parts(sc).join(' / ')
export const wildcard = (sc: Scope) => parts(sc).includes('*')

function kind(sc: Scope) {
  if (sc.project === 'inventory') {
    if (sc.environment === 'device') return '设备'
    if (sc.environment === 'server') return '服务器'
    if (sc.environment === 'service') return '服务'
  }
  if (sc.project === 'software' && sc.environment === 'product') return '产品'
  if (sc.project === 'engine' && sc.environment === 'graph') return '执行图'
  if (sc.environment === 'workspace' && sc.node === 'workspace') return '项目'
  return '资源'
}

// Index only this viewer's current directory. A matching object ID alone
// cannot identify a scope, and another provider cannot supply a missing name.
export class ScopeLabels {
  readonly choices = new Map<string, Scope>()
  private readonly targets = new Map<string, PermissionTarget[]>()
  private readonly ids = new Map<string, string | null>()

  constructor(targets: PermissionTarget[]) {
    for (const t of targets) {
      if (wildcard(t.scope)) continue
      const key = scopeKey(t.scope)
      this.choices.set(key, t.scope)
      const group = this.targets.get(key) ?? []
      group.push(t)
      this.targets.set(key, group)
      for (const id of parts(t.scope)) {
        const short = shortID(id)
        this.ids.set(short, !this.ids.has(short) || this.ids.get(short) === id ? id : null)
      }
    }
  }

  private subject(sc: Scope, permissions?: string[]) {
    const matches = this.targets.get(scopeKey(sc))?.filter(t =>
      !permissions || permissions.some(p => p.startsWith(t.module + '.')))
    const first = matches?.[0]
    return first?.name && matches?.every(t => t.id === first.id && t.name === first.name) ? first : undefined
  }

  private compact = (id: string) => this.ids.get(shortID(id)) === null ? id : shortID(id)

  text(sc: Scope, permissions?: string[]) {
    if (wildcard(sc)) return parts(sc).every(v => v === '*') ? '全空间' : parts(sc).map(this.compact).join(' / ')
    const name = this.subject(sc, permissions)?.name
    const coordinates = parts(sc).map(this.compact).join(' / ')
    if (!name) return coordinates
    const identity = kind(sc) !== '资源' && sc.node === sc.object ? this.compact(sc.object) : coordinates
    return name + ' / ' + kind(sc) + ' · ' + identity
  }

  terms(sc: Scope, permissions?: string[]) {
    const target = this.subject(sc, permissions)
    return [this.text(sc, permissions), scopeName(sc), target?.id ?? '', ...nameTerms(target?.name)]
  }
}

// Changing a parent invalidates every descendant. Only a unique object in
// the selected project, environment and node may be filled automatically.
export function selectDimension(scope: Scope, key: keyof Scope, id: string, targets: PermissionTarget[]): Scope {
  const next = { ...emptyScope, [key]: id }
  for (const [parent] of dimensions) {
    if (parent === key) break
    next[parent] = scope[parent]
  }
  if (key === 'node') {
    const choices = new Set(targets.filter(({ scope: sc }) => !wildcard(sc) && sc.project === next.project &&
      sc.environment === next.environment && sc.node === id).map(t => t.scope.object))
    if (choices.size === 1) next.object = [...choices][0]!
  }
  return next
}
