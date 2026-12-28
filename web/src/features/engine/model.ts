import type { GraphDraft, GraphNode, GraphPort, GraphRecord, GraphValue, StepSpec } from '../../api/generated'

export const requestKey = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')

export const channels: Record<string, string> = {
  MANUAL: '手动', API: '接口', WEBHOOK: 'Webhook', CRON: '定时', UPSTREAM: '上游完成',
  FLOW_CALL: '执行图调用', RESOURCE_EVENT: '资源事件', APP: '控制应用',
}
export const named = (items: Record<string, string>) => Object.entries(items).map(([value, label]) => ({ label, value }))
export const blank = (): GraphRecord => ({
  id: '', revision: 0, latest: 0, versions: [], actions: ['engine.edit'], name: '', draft: { nodes: [], edges: [] },
})
export function specFor(n: GraphNode, catalog: StepSpec[]) {
  return catalog.find(s => s.type === n.type && s.version === n.version)
}
export const title = (n: GraphNode, catalog: StepSpec[]) => n.label || specFor(n, catalog)?.title || n.type
export const coord = (n: number) => Math.max(-100000, Math.min(100000, Math.round(n)))
export function nodeOf(id: string, type: string, x: number, y: number, version = 1): GraphNode {
  return { id, type, version, x: coord(x), y: coord(y), sources: [] }
}
export function freeId(draft: GraphDraft, prefix = 'step') {
  const ids = new Set(draft.nodes.map(n => n.id))
  let i = 1
  while (ids.has(prefix + i)) i++
  return prefix + i
}
export function addition(): GraphDraft {
  const number = (name: string, label: string): GraphPort => ({ name, label, kind: 'number', required: true })
  return {
    nodes: [
      { ...nodeOf('start', 'engine.start', 0, 0), parameters: [{ ...number('n', '起始值'), default: '0' }] },
      { ...nodeOf('plus', 'engine.add', 245, 0), inputs: [{ name: 'left', from: 'start', port: 'n' }, { name: 'right', value: '1' }] },
      { ...nodeOf('end', 'engine.end', 490, 0), inputs: [{ name: 'total', from: 'plus', port: 'value' }], outputs: [number('total', '计算结果')] },
    ],
    edges: [{ from: 'start', to: 'plus' }, { from: 'plus', to: 'end' }],
  }
}
export function delay(): GraphDraft {
  return {
    nodes: [
      nodeOf('start', 'engine.start', 0, 0),
      { ...nodeOf('delay', 'engine.wait', 245, 0), inputs: [{ name: 'seconds', value: '10' }] },
      nodeOf('end', 'engine.end', 490, 0),
    ],
    edges: [{ from: 'start', to: 'delay' }, { from: 'delay', to: 'end' }],
  }
}
export const templates = [
  { name: '数值加一', description: '起始值默认为 0，输出结果 total。', create: addition },
  { name: '延迟完成', description: '等待 10 秒后结束，可调整等待时间。', create: delay },
]

// Allocate all names first so both edges and typed references are internal
// to the appended fragment. Imported templates never turn on an entry.
export function append(draft: GraphDraft, fragment: GraphDraft): GraphDraft {
  const ids = new Set(draft.nodes.map(n => n.id))
  const names = new Map<string, string>()
  const y = draft.nodes.length ? Math.max(...draft.nodes.map(n => n.y)) + 160 : 0
  for (const n of fragment.nodes) {
    let id = n.id
    for (let i = 2; ids.has(id); i++) id = n.id.slice(0, 56) + '_' + i
    ids.add(id)
    names.set(n.id, id)
  }
  const rename = (id: string) => names.get(id) ?? id
  const nodes = fragment.nodes.map(n => ({
    ...n, id: rename(n.id), sources: [], y: coord(n.y + y),
    inputs: n.inputs?.map(v => v.from ? { ...v, from: rename(v.from) } : v),
  }))
  return {
    nodes: [...draft.nodes, ...nodes],
    edges: [...draft.edges, ...fragment.edges.map(e => ({ ...e, from: rename(e.from), to: rename(e.to) }))],
  }
}
export function replace(d: GraphDraft, id: string, next: GraphNode): GraphDraft {
  const rename = (name: string) => name === id ? next.id : name
  return {
    nodes: d.nodes.map(n => n.id === id ? next : n.inputs && id !== next.id
      ? { ...n, inputs: n.inputs.map(v => v.from === id ? { ...v, from: next.id } : v) } : n),
    edges: d.edges.map(e => ({ ...e, from: rename(e.from), to: rename(e.to) })),
  }
}
export function remove(d: GraphDraft, id: string): GraphDraft {
  return {
    nodes: d.nodes.filter(n => n.id !== id).map(n => n.inputs?.some(v => v.from === id)
      ? { ...n, inputs: n.inputs.filter(v => v.from !== id) } : n),
    edges: d.edges.filter(e => e.from !== id && e.to !== id),
  }
}
export function arrange(d: GraphDraft): GraphDraft {
  const ranks = new Map<string, number>()
  for (let i = 0; i < d.nodes.length; i++) {
    const before = ranks.size
    for (const n of d.nodes) {
      if (ranks.has(n.id)) continue
      const incoming = d.edges.filter(e => e.to === n.id).map(e => e.from)
      if (incoming.every(id => ranks.has(id))) ranks.set(n.id, Math.max(0, ...incoming.map(id => (ranks.get(id) ?? 0) + 1)))
    }
    if (before === ranks.size) break
  }
  const next = new Map<number, number>()
  return { ...d, nodes: d.nodes.map(n => {
    const rank = ranks.get(n.id) ?? 0
    const y = next.get(rank) ?? 0
    next.set(rank, y + 142)
    return { ...n, x: rank * 250, y }
  }) }
}

export function selected(value: string): string[] | null {
  try {
    const items: unknown = JSON.parse(value)
    return Array.isArray(items) && items.every(v => typeof v === 'string') ? items : null
  } catch { return null }
}
export function safePort(p: GraphPort) {
  return !/^matrestra_/i.test(p.name) && (p.kind === 'credential' || !/(?:password|passwd|token|secret|authorization|api[_-]?key|credential|private[_-]?key)$/i.test(p.name))
}
export function validText(value: string, limit: number) {
  return Array.from(value).length <= limit && !/[\x00\r\n]|-----BEGIN .*PRIVATE KEY|(?:password|token|passwd|secret|authorization|api[_-]?key)\s*[:=]\s*\S|:\/\/[^/\s]+:[^/\s]+@/i.test(value)
}
export function valid(p: GraphPort, value: string) {
  if (!safePort(p) || (p.required && !value.trim()) || !validText(value, 1024)) return false
  if (p.kind === 'credential') return /^[a-zA-Z0-9_-]{1,80}@[1-9][0-9]{0,15}$/.test(value)
  if (p.kind === 'repository' || p.kind === 'artifact') return /^[A-Z2-7]{26}$/.test(value)
  if (p.kind === 'integer') return /^(?:0|-?[1-9][0-9]{0,18})$/.test(value) && BigInt.asIntN(64, BigInt(value)) === BigInt(value)
  if (p.kind === 'multi') {
    const items = selected(value)
    return !!items && (!p.required || items.length > 0) && items.length <= (p.limit ?? 0) && new Set(items).size === items.length && items.every(v => p.options?.includes(v))
  }
  if (p.kind === 'number') return /^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[Ee][+-]?[0-9]+)?$/.test(value) && Number.isFinite(Number(value))
  if (p.kind === 'boolean') return value === 'true' || value === 'false'
  if (p.kind === 'select') return p.options?.includes(value) ?? false
  return p.kind === 'text'
}
export function acceptable(ports: GraphPort[], values: GraphValue[], source: string) {
  return ports.every(p => {
    const supplied = values.find(v => v.name === p.name)
    if (p.setting) return !supplied
    if (!supplied) return !p.required || p.default != null
    return valid(p, supplied.value) && (!p.overrides?.length || p.overrides.includes(source))
  })
}

export type Document = Pick<GraphRecord, 'name' | 'draft'>
export type History = { past: Document[]; current: Document; future: Document[] }
export const initial = (v: Document): History => ({ past: [], current: { name: v.name, draft: v.draft }, future: [] })
export function transition(h: History, op: Document | 'undo' | 'redo'): History {
  if (op === 'undo') {
    const last = h.past.at(-1)
    return last ? { past: h.past.slice(0, -1), current: last, future: [h.current, ...h.future] } : h
  }
  if (op === 'redo') {
    const next = h.future[0]
    return next ? { past: [...h.past, h.current], current: next, future: h.future.slice(1) } : h
  }
  return { past: [...h.past.slice(-49), h.current], current: op, future: [] }
}
