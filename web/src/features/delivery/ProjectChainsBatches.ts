import type { DeployTarget, GraphDraft, GraphNode, NodeGroup } from '../../api/generated'
import { append, arrange, nodeOf } from '../engine/model.ts'
import { fragment, type Selection } from './templates.ts'
import { productPort } from '../../api/productPorts.ts'

export const sameService = (a: DeployTarget, b: DeployTarget) => a.projectId === b.projectId && a.service === b.service &&
  a.stage === b.stage && a.machine.environment === b.machine.environment

export function preferredProduct(choices: { value: string }[], names: string[], explicit?: string) {
  const available = (id: string) => choices.some(v => v.value === id)
  if (explicit !== undefined && (!explicit || available(explicit))) return explicit
  if (names.length) return names.map(productPort).find(available) ?? ''
  return choices.length === 1 ? choices[0]!.value : ''
}

// Expand a group only against this project's authorized service instances.
// Membership isn't retained as a live selector in a published deployment.
export function candidates(first: DeployTarget, targets: DeployTarget[], group?: NodeGroup) {
  const members = group?.members.map(m => m.id)
  return targets.filter(t => t.id !== first.id && sameService(first, t) &&
    (!members || group?.servers && !group.retired && members.includes(t.machine.target)))
}

// Three independent entries share the selected build and deployment pins,
// so running just a build never traverses either deployment branch.
export function firstRelease(config: Selection, targets: DeployTarget[], size: number): GraphDraft {
  const recipes = [['BUILD_DISTRIBUTE', '构建并部署'], ['BUILD_ONLY', '仅构建'], ['HISTORY_DEPLOY', '部署已有产物']] as const
  let graph: GraphDraft = { nodes: [], edges: [] }
  for (const [recipe, label] of recipes) {
    const draft = batches(fragment({ ...config, recipe }), targets, size)
    draft.nodes[0]!.label = label
    graph = append(graph, draft)
  }
  return graph
}

export function runtimeChoices(draft: GraphDraft, profile: boolean, target: boolean): GraphDraft {
  if (!profile && !target) return draft
  const destinations = new Map<string, string>()
  for (const start of draft.nodes.filter(n => n.type === 'engine.start')) {
    const reachable = new Set([start.id])
    for (const id of reachable) for (const e of draft.edges) if (e.from === id) reachable.add(e.to)
    for (const id of reachable) destinations.set(id, start.id)
  }
  const nodes = draft.nodes.map(n => ({ ...n, parameters: n.parameters?.slice() }))
  for (const n of nodes) {
    const key = n.type === 'delivery.shell' && profile ? 'profile' : n.type === 'delivery.deploy' && target ? 'target' : ''
    if (!key) continue
    const entry = nodes.find(v => v.id === destinations.get(n.id))
    if (!entry) continue
    const fields = entry.parameters ??= []
    const value = n.inputs?.find(i => i.name === key)?.value
    if (!fields.some(p => p.name === key)) fields.push({ name: key, kind: 'text', required: true, default: value,
      label: key === 'target' ? '部署服务' : '构建配置' })
    n.inputs = [...(n.inputs ?? []).filter(i => i.name !== key), { name: key, from: entry.id, port: key }]
  }
  return { ...draft, nodes }
}

export function batches(template: GraphDraft, targets: DeployTarget[], size: number): GraphDraft {
  const deploy = template.nodes.find(n => n.type === 'delivery.deploy')
  if (!deploy || targets.length < 2 || !Number.isInteger(size) || size < 1) return template
  const nodes = template.nodes.filter(n => n.type !== 'engine.end' && n.id !== deploy.id)
  const end = template.nodes.find(n => n.type === 'engine.end')!
  const edges = template.edges.filter(e => e.to !== deploy.id && e.from !== deploy.id)
  let tail = nodes.at(-1)!.id
  function connect(node: GraphNode, parents: string[]) {
    nodes.push(node)
    for (const from of parents) edges.push({ from, to: node.id })
    return node.id
  }
  for (let i = 0; i < targets.length; i += size) {
    const batch = targets.slice(i, i + size)
    const order = 1 + i / size
    const label = '第 ' + order + ' 批'
    if (batch.length > 1) tail = connect({ ...nodeOf('batch' + order, 'engine.parallel', 0, 0), label }, [tail])
    const branches = batch.map((t, index) => connect({
      ...deploy, id: 'deploy' + (i + index + 1), label: Array.from(label + ' · ' + t.name).slice(0, 120).join(''),
      inputs: [...(deploy.inputs ?? []).filter(p => p.name !== 'target'), { name: 'target', value: t.id + '@' + t.revision }],
    }, [tail]))
    tail = branches.length === 1 ? branches[0]! :
      connect({ ...nodeOf('join' + order, 'engine.join', 0, 0), label: label + '完成' }, branches)
  }
  // A branch-local operation cannot dominate a shared tail. Each receipt is
  // retrieved by step attempt instead of claiming a single deployment output.
  connect({ ...end, inputs: end.inputs?.filter(v => v.name !== 'deployment'), outputs: end.outputs?.filter(v => v.name !== 'deployment') }, [tail])
  return arrange({ nodes, edges })
}
