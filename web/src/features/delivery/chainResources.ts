import type { ProjectServiceResult, ProjectUse, RepoLock, RepoSet, TargetPage } from '../../api/generated'

export interface ServiceReceipt {
  service: ProjectServiceResult
  machine?: ProjectUse
}

// A service key is reusable after deletion. Bind only the exact new instance,
// still at its original revision and visible under the same machine grant.
export function registeredTarget(project: string, { service, machine }: ServiceReceipt, page: TargetPage) {
  if (!page.canConfigure || !service.firstTargetId || !machine || machine.projectId !== project ||
    service.projectId !== project || service.remove || machine.purpose !== 'AUTOMATE' || machine.field !== 'summary') return
  const current = page.services.find(v => v.projectId === project && v.service === service.service)
  if (!current || current.remove || current.revision !== service.revision || current.name !== service.name) return
  const target = page.targets.find(v => v.id === service.firstTargetId)
  if (!target || target.remove || target.revision !== 1 || target.projectId !== project ||
    target.service !== service.service || target.name !== service.name) return
  const actual = target.machine
  if (actual.projectId !== project || actual.environment !== machine.environment || actual.reference !== machine.reference ||
    actual.purpose !== machine.purpose || actual.target !== machine.target || actual.targetRevision !== machine.targetRevision ||
    actual.capability !== machine.capability || actual.entry !== machine.entry || actual.field !== machine.field) return
  return target
}

// A lock belongs to the complete repository revision, not just the new alias.
// Only accept an exact id returned by the current user's runnable history.
export function registeredLock(project: string, set: RepoSet, saved: RepoLock, visible: RepoLock[]) {
  if (set.projectId !== project || !saved.id || !saved.digest || saved.projectId !== project ||
    set.revision !== saved.revision || !set.items.length || visible.length !== 1) return
  const lock = visible[0]!
  if (lock.id !== saved.id || lock.projectId !== project || lock.revision !== set.revision ||
    lock.digest !== saved.digest || lock.pins.length !== set.items.reduce((n, r) => n + 1 + r.submodules.length, 0)) return
  if (set.items.every(r => lock.pins.some(p => p.alias === r.alias && p.origin === r.origin &&
    p.directory === r.directory && p.ref === r.ref && !!p.commit) &&
    r.submodules.every(m => lock.pins.some(p => p.alias === r.alias + '/' + m.path && p.origin === m.origin && !!p.commit)))) return lock.id
}
