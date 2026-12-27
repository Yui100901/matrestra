import type { GraphDraft, GraphInput, GraphNode, GraphPort, StepSpec } from '../../api/generated'
import { arrange, coord, freeId, nodeOf, specFor } from './model.ts'
import { portName } from '../../api/productPorts.ts'
import { fromEntry } from './projectPlan.ts'

export function duplicateNode(draft: GraphDraft, node: GraphNode) {
  const id = freeId(draft, node.id.slice(0, 54) + '_copy')
  const copy = { ...node, id, sources: [], y: coord(node.y + 125),
    label: node.label ? Array.from(node.label).slice(0, 115).join('') + '（副本）' : undefined }
  return { draft: { ...draft, nodes: [...draft.nodes, copy] }, id }
}

function output(node: GraphNode, name: string, catalog: StepSpec[]) {
  if (node.type === 'engine.start') return node.parameters?.find(p => p.name === name)
  const product = portName(name)
  if (node.type === 'delivery.shell' && product) return { name, kind: 'artifact', label: product, required: true }
  return specFor(node, catalog)?.outputs.find(p => p.name === name)
}

function portNameFor(name: string, ports: GraphPort[]) {
  let key = name
  for (let i = 2; ports.some(v => v.name === key); i++) key = name.slice(0, 56) + '_' + i
  return key
}

export type Extraction = { error: string; draft?: GraphDraft }

// Keep the original graph intact. A call schedules a child asynchronously
// and cannot substitute for a block whose results are consumed downstream.
export function extract(draft: GraphDraft, ids: string[], catalog: StepSpec[]): Extraction {
  const selected = new Set(ids)
  const group = draft.nodes.filter(n => selected.has(n.id))
  if (!group.length || group.some(n => n.type === 'engine.start' || n.type === 'engine.end'))
    return { error: '请选择要提取的处理步骤，开始与结束节点会自动生成。' }
  const edges = draft.edges.filter(e => selected.has(e.from) && selected.has(e.to))
  const starts = group.filter(n => !edges.some(e => e.to === n.id))
  const ends = group.filter(n => !edges.some(e => e.from === n.id))
  const first = starts[0], last = ends[0]
  if (!first || !last || starts.length !== 1 || ends.length !== 1 ||
      fromEntry({ nodes: group, edges }, first.id).length !== group.length ||
      draft.edges.some(e => selected.has(e.from) && !selected.has(e.to) && e.from !== last.id ||
        selected.has(e.to) && !selected.has(e.from) && e.to !== first.id) ||
      ['engine.branch', 'engine.switch', 'engine.parallel'].includes(last.type))
    return { error: '请选择连续且只有一个入口和出口的步骤。分支需包含全部分路与汇合点。' }
  const start = nodeOf(freeId(draft, 'start'), 'engine.start', 0, 0)
  start.sources = ['MANUAL', 'FLOW_CALL']
  const end = nodeOf(freeId(draft, 'end'), 'engine.end', 0, 0)
  const parameters: GraphPort[] = [], outputs: GraphPort[] = [], inputs: GraphInput[] = []
  const refs = new Map<string, string>()
  let invalid = false
  const nodes = group.map(node => ({ ...node, inputs: node.inputs?.map(binding => {
    if (!binding.from || selected.has(binding.from)) return binding
    const key = binding.from + '.' + binding.port
    let name = refs.get(key)
    if (!name) {
      const source = draft.nodes.find(v => v.id === binding.from)
      const p = source && binding.port && output(source, binding.port, catalog)
      if (!p) { invalid = true; return binding }
      name = portNameFor(p.name, parameters)
      parameters.push({ ...p, name })
      refs.set(key, name)
    }
    return { ...binding, from: start.id, port: name }
  }) }))
  for (const downstream of draft.nodes.filter(n => !selected.has(n.id))) for (const v of downstream.inputs ?? []) {
    if (!v.from || !selected.has(v.from) || inputs.some(i => i.from === v.from && i.port === v.port)) continue
    const source = group.find(n => n.id === v.from)
    const p = source && v.port && output(source, v.port, catalog)
    if (!p) { invalid = true; continue }
    const name = portNameFor(p.name, outputs)
    outputs.push({ ...p, name })
    inputs.push({ name, from: v.from, port: v.port })
  }
  if (invalid) return { error: '选区存在无法解析的外部引用，请先检查步骤和绑定。' }
  if (parameters.length > 32 || outputs.length > 32) return { error: '提取后入口或输出超过 32 项，请缩小选区。' }
  return { error: '', draft: arrange({
    nodes: [{ ...start, parameters }, ...nodes, { ...end, outputs, inputs }],
    edges: [{ from: start.id, to: first.id }, ...edges, { from: last.id, to: end.id }],
  }) }
}

// A copied template never inherits automation. Existing fixed bindings and
// versions remain visible and must be rechecked on the new graph.
export function asTemplate(draft: GraphDraft): GraphDraft {
  return { ...draft, nodes: draft.nodes.map(n => n.type !== 'engine.start' ? n : { ...n, sources: [] }) }
}
