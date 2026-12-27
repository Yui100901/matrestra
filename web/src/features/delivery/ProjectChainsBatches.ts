import type { DeployTarget, GraphDraft, GraphNode, NodeGroup } from '../../api/generated'
import { arrange, nodeOf } from '../engine/model.ts'

export const sameService = (a: DeployTarget, b: DeployTarget) => a.projectId === b.projectId && a.service === b.service &&
  a.stage === b.stage && a.machine.environment === b.machine.environment

// Expand a group only against this project's authorized service instances.
// Membership isn't retained as a live selector in a published deployment.
export function candidates(first: DeployTarget, targets: DeployTarget[], group?: NodeGroup) {
  const members = group?.members.map(m => m.id)
  return targets.filter(t => t.id !== first.id && sameService(first, t) &&
    (!members || group?.servers && !group.retired && members.includes(t.machine.target)))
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
