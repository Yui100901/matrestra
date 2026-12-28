import type { BuildProfile, DeployTarget, GraphDraft, GraphNode, GraphPort, GraphValue } from '../../api/generated'
import { portName } from '../../api/productPorts.ts'

// A graph can contain several independent entries. Only review the part that
// can run from the selected entry, including both sides of conditional paths.
export function fromEntry(draft: GraphDraft, entry: string) {
  const ids = new Set([entry])
  for (const id of ids) for (const edge of draft.edges) if (edge.from === id) ids.add(edge.to)
  return draft.nodes.filter(node => ids.has(node.id))
}

type Resources = {
  profiles: BuildProfile[]; targets: DeployTarget[]
  canBuild: boolean; canDeploy: boolean; canExecute: boolean
}
const origin = (n: GraphNode, name: string) => n.inputs?.find(i => i.name === name)
const pin = (v: BuildProfile | DeployTarget) => v.id + '@' + v.revision

export type ResourceSelection = {
  products?: NonNullable<GraphPort['product']>[]; kind: string; id: string; labels: string[]; executable: boolean; directory?: boolean; platforms: string[]
}

function resourceBinding(node: GraphNode) {
  return node.type === 'delivery.shell' ? 'profile' : node.type === 'delivery.deploy' ? 'target' : ''
}

// Resolve only direct entry references for the preview. An output from a
// preceding step is not known until that step actually executes.
export function deliveryInput(nodes: GraphNode[], entry: string, parameter: string) {
  for (const node of nodes) {
    const name = resourceBinding(node)
    if (name && node.inputs?.some(i => i.name === name && i.from === entry && i.port === parameter)) return name
  }
  return ''
}

export function resolvedDelivery(nodes: GraphNode[], entry: GraphNode, inputs: GraphValue[]) {
  return nodes.map(node => {
    const name = resourceBinding(node)
    if (!name) return node
    return { ...node, inputs: node.inputs?.map(i => {
      if (i.name !== name || i.from !== entry.id || !i.port) return i
      const p = entry.parameters?.find(p => p.name === i.port)
      if (!p || p.setting) return i
      return { name, value: inputs.find(v => v.name === i.port)?.value ?? p.default }
    }) }
  })
}

// A historical artifact can be pinned on the node, inherited from the
// entry default or supplied manually. Verify it once even for a whole batch.
export function resourceSelections(nodes: GraphNode[], entry: GraphNode, inputs: GraphValue[]) {
  const selected = new Map<string, ResourceSelection>()
  const value = (name: string) => inputs.find(i => i.name === name)?.value ?? entry.parameters?.find(p => p.name === name)?.default
  function add(kind: string, id: string | null | undefined, label: string, node?: GraphNode) {
    if (!id || !['repository', 'artifact'].includes(kind)) return
    const key = kind + '/' + id
    const item: ResourceSelection = selected.get(key) ?? { kind, id, labels: [], executable: false, platforms: [] }
    if (!item.labels.includes(label)) item.labels.push(label)
    if (kind === 'artifact' && node?.type === 'delivery.shell') item.directory = true
    if (node?.type === 'containers.build' || node?.type === 'containers.dockerfile') {
      if (node.type === 'containers.dockerfile') item.directory = true
      else item.executable = true
      const platform = origin(node, 'platform')?.value
      if (platform && !item.platforms.includes(platform)) item.platforms.push(platform)
    }
    selected.set(key, item)
  }
  for (const p of entry.parameters ?? []) {
    add(p.kind, value(p.name), p.label || p.name)
    const item = selected.get('artifact/' + value(p.name))
    if (item && p.product) (item.products ??= []).push(p.product)
  }
  for (const node of nodes) {
    const kind = node.type === 'delivery.shell' ? 'repository' : 'artifact'
    if (!['delivery.shell', 'delivery.deploy', 'containers.build', 'containers.dockerfile'].includes(node.type)) continue
    if (node.type === 'delivery.shell') {
      const source = origin(node, 'workspace')
      if (source) add('artifact', source.from === entry.id && source.port ? value(source.port) : source.value, node.label || node.id, node)
    }
    const binding = origin(node, kind)
    if (binding) add(kind, binding.from === entry.id && binding.port ? value(binding.port) : binding.value, node.label || node.id, node)
  }
  return [...selected.values()]
}

export function projectPlan(nodes: GraphNode[], resources: Resources) {
  return nodes.filter(n => n.type === 'delivery.shell' || n.type === 'delivery.deploy').map(node => {
    const build = node.type === 'delivery.shell'
    const input = origin(node, build ? 'profile' : 'target')
    const profile = build ? resources.profiles.find(p => pin(p) === input?.value) : undefined
    const target = build ? undefined : resources.targets.find(t => pin(t) === input?.value)
    const artifact = origin(node, 'artifact')
    const upstream = nodes.find(n => n.id === artifact?.from && n.type === 'delivery.shell')
    const producer = upstream && resources.profiles.find(v => pin(v) === origin(upstream, 'profile')?.value)
    const product = portName(artifact?.port)
    const production = target?.stage === 'production'
    let issue = ''
    if (!input?.from && !profile && !target) issue = (build ? '构建配置' : '部署服务') + '不可见或修订已改变。请在画布中重新选择并发布。'
    else if (build && origin(node, 'workspace') && origin(node, 'repository')) issue = '仓库和历史工作目录只能选一种，请先调整构建节点。'
    else if (profile && !resources.canBuild) issue = '缺少项目构建权限。'
    else if (target && !(production ? resources.canExecute : resources.canDeploy)) issue = production ? '缺少生产执行权限。' : '缺少测试部署权限。'
    else if (product && producer && !producer.products?.some(p => p.name === product)) issue = '上游产物已变更，请重新选择。'
    return { node, build, input, profile, target, artifact, product, issue,
      transfer: target && producer ? producer.machine.target === target.machine.target ? '同机部署' : '跨机部署' : '' }
  })
}
