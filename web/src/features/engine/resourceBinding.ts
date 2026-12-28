import type { GraphDraft, GraphNode } from '../../api/generated'
import { fromEntry } from './projectPlan.ts'

// Runtime-bound nodes keep their input edge. Only the identified start
// parameter changes. A fixed setting or a shared text field used for a
// different purpose must not silently become a deployment target.
export function entryResource(draft: GraphDraft, node: GraphNode) {
  const key = node.type === 'delivery.shell' ? 'repository' : node.type === 'delivery.deploy' ? 'target' : ''
  if (!key || node.version !== 1 || key === 'repository' && node.inputs?.some(i => i.name === 'workspace')) return
  const matches = node.inputs?.filter(i => i.name === key)
  if (matches?.length !== 1) return
  const input = matches[0]!
  if (!input.from || !input.port || input.value != null) return
  const entries = draft.nodes.filter(v => v.id === input.from)
  if (entries.length !== 1) return
  const entry = entries[0]!
  if (entry.type !== 'engine.start' || entry.version !== 1 || !fromEntry(draft, entry.id).some(v => v.id === node.id)) return
  const parameters = entry.parameters ?? []
  const ports = parameters.filter(p => p.name === input.port)
  if (ports.length !== 1) return
  const port = ports[0]!
  if (port.setting || port.kind !== (key === 'target' ? 'text' : 'repository')) return
  const used = draft.nodes.filter(n => n.inputs?.some(i => i.from === entry.id && i.port === port.name))
  if (key === 'target' && used.some(v => v.type !== 'delivery.deploy' ||
    v.inputs?.some(i => i.from === entry.id && i.port === port.name && i.name !== key))) return
  return {
    key, port, consumers: used.length, entry: entry.id,
    apply: (value?: string): GraphDraft => ({
      ...draft,
      nodes: draft.nodes.map(n => n !== entry ? n : {
        ...entry, parameters: parameters.map(p => p !== port ? p : { ...p, default: value }),
      }),
    }),
  }
}
