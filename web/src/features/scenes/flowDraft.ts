import type { Account, SceneChange, SceneInstance, SceneOperation } from '../../api/generated'
import type { ListMemory } from '../../patterns/visits'
import { empty, templateFor, type Data } from './common'
import { fresh } from './Operation'

// Each visit belongs to a mounted account workspace. Store only the fields
// allowed for a detour to the graph directory, never a preview or a graph.
type Pending = {
  member: string; space: string; project: string; instance: string; revision: number
  template: string; templateVersion: number
  name: string; key: string; version: number; source: string
}
const drafts = new WeakMap<ListMemory, Pending>()

export function parkFlow(memory: ListMemory, account: Account, instance: SceneInstance, o: SceneOperation) {
  drafts.set(memory, {
    member: account.member.id, space: account.space.id, project: instance.projectId,
    instance: instance.id, revision: instance.revision, template: instance.templateId,
    templateVersion: instance.templateVersion, name: o.name, key: o.ref.key, version: o.ref.version, source: o.source,
  })
}

export function takeFlow(memory: ListMemory) {
  return drafts.get(memory)
}

export function forgetFlow(memory: ListMemory) {
  drafts.delete(memory)
}

export function resumeFlow(p: Pending, account: Account, data: Data, instance?: SceneInstance): SceneChange | undefined {
  const { detail, catalog } = data
  if (!instance || instance.disabled || !catalog.flows ||
    account.member.id !== p.member || account.space.id !== p.space || !account.scoped.includes('engine.read') ||
    detail.project.id !== p.project || instance.id !== p.instance || instance.revision !== p.revision ||
    instance.templateId !== p.template || instance.templateVersion !== p.templateVersion ||
    !catalog.access.some(a => a.instanceId === instance.id && a.publish) ||
    p.source === 'RESOURCE_EVENT' && !catalog.devices) return
  const template = templateFor(catalog.templates, instance)
  const latest = Math.max(0, ...catalog.operations.filter(o => o.ref.instanceId === p.instance && o.ref.key === p.key).map(o => o.ref.version))
  if (!template || latest + 1 !== p.version) return
  const operation = fresh(instance, template, false)
  operation.name = p.name
  operation.ref = { instanceId: p.instance, key: p.key, version: p.version }
  operation.source = p.source
  if (p.source === 'RESOURCE_EVENT') operation.inputs = []
  return { ...empty, action: 'publish', operation }
}
