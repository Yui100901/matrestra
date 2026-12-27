import type { GrantGroup, Role, Scope } from '../../api/generated'
import type { Period } from './GrantPeriod'
import type { DeviceRef, groupEligibility } from './groupEligibility'
import type { Directory } from './shared'
import { emptyScope, scopeKey } from './scopeLabels'

export type GroupDraft = Period & {
  name: string
  original?: GrantGroup
  role?: Pick<Role, 'id' | 'revision'>
  memberIds: string[]
  scopes: Scope[]
  scope: Scope
  basis: Record<string, string>
  pending?: string
  deviceFirst: boolean
  device?: DeviceRef
  permissionQuery: string
}
export const initial: GroupDraft = {
  name: '', memberIds: [], scopes: [], scope: emptyScope, basis: {}, start: '', end: '', deviceFirst: false, permissionQuery: '',
}
export const hasScope = (list: Scope[], target: Scope) => list.some(sc => scopeKey(sc) === scopeKey(target))

export function validateGroup(data: Directory, draft: GroupDraft, eligibility: ReturnType<typeof groupEligibility>,
  me: string, directory: boolean, until: number, now: number) {
  const old = draft.original
  const role = data.roles.find(r => r.id === draft.role?.id && r.revision === draft.role.revision)
  const match = eligibility.roles.find(v => v.role.id === role?.id)
  const choices = match?.choices ?? []
  const members = data.members.filter(m => (m.enabled && !m.installationRoot && m.id !== me && m.id !== old?.ownerId) || old?.memberIds.includes(m.id))
  const stale = !!old && !data.groups.some(g => g.id === old.id && g.revision === old.revision && g.roleRevision === old.roleRevision) ||
    !!draft.role && !role
  const replace = !old || old.scopes.length !== draft.scopes.length || draft.scopes.some(sc => !hasScope(old.scopes, sc))
  const expands = replace || draft.memberIds.some(id => !old?.memberIds.includes(id))
  const changed = expands || draft.memberIds.length !== old?.memberIds.length
  // The owner can still remove existing members after a ceiling expires.
  // Replacing scopes, even with a smaller set, regenerates bindings.
  const changedTargets = new Set(!draft.deviceFirst && role ? draft.scopes.filter(sc =>
    draft.basis[scopeKey(sc)] !== eligibility.basis(sc, role.permissions)).map(scopeKey) : [])
  const unavailable = expands && !!role && (!match || (!!until && until <= now) ||
    draft.scopes.some(sc => !choices.some(t => scopeKey(t.scope) === scopeKey(sc))))
  const staleMembers = expands && draft.memberIds.some(id => id === me || id === old?.ownerId ||
    directory && !members.some(m => m.id === id && m.enabled && !m.installationRoot))
  const tooMany = draft.scopes.length * draft.memberIds.length > 1000
  const wrongDevice = draft.deviceFirst && (!eligibility.device || draft.scopes.length !== 1 ||
    !hasScope(draft.scopes, eligibility.device.scope))
  const blocked = !draft.name.trim() || !role || !changed || !draft.scopes.length || !old && !draft.memberIds.length ||
    stale || staleMembers || tooMany || unavailable || wrongDevice || expands && changedTargets.size > 0
  return { role, match, choices, members, stale, staleMembers, tooMany, unavailable, changedTargets, expands, blocked }
}
