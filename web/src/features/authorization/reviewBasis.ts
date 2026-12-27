import type { ChangeImpact, Delegate, RoleChange, Scope } from '../../api/generated'
import type { Directory } from './shared'
import { scopeKey } from './scopeLabels'

// Compare the authority and identities used for this review, never a display
// name or a shortened ID. Reordering the directory or losing a label alone
// does not change a coordinate. A replaced target at the same coordinate does.
function basis(data: Directory, members: string[], permissions: string[], scopes: Scope[]) {
  const people = new Set(members)
  const points = new Set(permissions)
  const providers = new Set(permissions.map(p => p.split('.')[0]))
  const selected = new Set(scopes.map(scopeKey))
  return [
    data.revision,
    data.members.filter(m => people.has(m.id)).map(m => [m.id, m.revision, m.kind, m.enabled, m.installationRoot]).sort(),
    data.permissions.filter(p => points.has(p.id)).map(p =>
      [p.id, p.version, p.enabled, p.assignable, p.limitVersion, p.delegation]).sort(),
    data.targets.filter(t => providers.has(t.module) && selected.has(scopeKey(t.scope)))
      .map(t => [t.module, t.id, t.revision, scopeKey(t.scope)]).sort(),
  ]
}

export function delegationBasis(data: Directory, entry: Delegate) {
  return JSON.stringify(basis(data, [entry.memberId], [entry.permission, 'iam.delegation'], [entry.scope]))
}

export function changeBasis(data: Directory, change: RoleChange, impact: ChangeImpact) {
  const group = data.groups.find(g => g.id === change.updateGroup?.id)
  const next = change.createGroup ?? change.updateGroup
  const ids = new Set([...impact.affected, ...impact.remaining, change.withdraw?.id])
  const bindings = data.bindings.filter(b => ids.has(b.id))
  const roles = new Set([group?.roleId, change.createGroup?.roleId, change.grant?.roleId,
    change.update?.id, change.copy?.id, ...bindings.map(b => b.roleId)])
  const selected = data.roles.filter(r => roles.has(r.id))
  const members = [...impact.members, ...next?.memberIds ?? [], ...group?.memberIds ?? [], ...bindings.map(b => b.memberId)]
  if (change.grant) members.push(change.grant.memberId)
  const scopes = [...next?.scopes ?? [], ...group?.scopes ?? [], ...change.grant?.scopes ?? [], ...bindings.flatMap(b => b.scopes)]
  const permissions = [...selected.flatMap(r => r.permissions), ...impact.added, ...impact.removed]
  return JSON.stringify([
    basis(data, members, permissions, scopes),
    selected.map(r => [r.id, r.revision, r.state, r.permissions.toSorted()]).sort(),
    group && [group.revision, group.roleRevision, group.memberIds.toSorted(), group.scopes.map(scopeKey).sort()],
    bindings.map(b => [b.id, b.revision, b.roleId, b.roleRevision, b.memberId, b.revoked, b.scopes.map(scopeKey).sort()]).sort(),
  ])
}
