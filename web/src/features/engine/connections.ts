import type { GraphDraft, GraphEdge, GraphNode } from '../../api/generated'
import { validText } from './model.ts'

// An empty endpoint means the user has selected just one port. A saved
// edge is identified by its object, never by a position after undo/delete.
export type Connection = { from: string; to: string; edge?: GraphEdge }

export function portSelection(current: Connection | undefined, side: 'from' | 'to', id: string): Connection | undefined {
  const pending = current && (!current.from || !current.to) ? current : undefined
  if (pending?.[side] === id) return
  return { from: '', to: '', ...pending, [side]: id }
}

export function conditionName(node: GraphNode, when = '') {
  if (node.type === 'engine.switch') return when === 'default' ? '默认分支' : when
  if (node.type === 'engine.branch') return when === 'true' ? '成立' : when === 'false' ? '不成立' : when
  return when === 'partial' ? '部分完成' : when || '正常'
}

export function connectionIssue(draft: GraphDraft, edge: GraphEdge, previous?: GraphEdge): string {
  const { from, to, when = '' } = edge
  const a = draft.nodes.find(n => n.id === from), b = draft.nodes.find(n => n.id === to)
  if (!a || !b || previous && !draft.edges.includes(previous)) return '连线已变化，请重新选择。'
  if (from === to) return '不能连接节点自身。'
  if (a.type === 'engine.end' || b.type === 'engine.start') return '结束节点不能出线，开始节点不能接收入线。'
  if (!previous && draft.edges.length >= 1024) return '每张图最多 1024 条连线。'
  const others = draft.edges.filter(e => e !== previous)
  if (others.some(e => e.from === from && e.to === to && (e.when ?? '') === when)) return '相同条件的连线已存在。'
  if (a.type === 'engine.branch' || a.type === 'engine.switch') {
    if (a.type === 'engine.branch') {
      if (!['true', 'false'].includes(when)) return '请选择成立或不成立。'
    } else if (!when.trim() || !validText(when, 80)) {
      return '请填写 1 至 80 个字符的分支值，不要包含凭据或换行。'
    }
    if (others.some(e => e.from === from && e.when === when)) return '该条件已用于另一条出线。'
  } else if (when && when !== 'partial') return '普通连线只支持正常或部分完成。'

  // A new edge would close a cycle if its target can already reach its source.
  // Allow repairing conditions on an incomplete draft without rewriting paths.
  if (!previous || previous.from !== from || previous.to !== to) {
    const next = new Map<string, string[]>()
    for (const e of others) {
      if (!next.has(e.from)) next.set(e.from, [])
      next.get(e.from)!.push(e.to)
    }
    const reachable = new Set([to])
    for (const id of reachable) {
      if (id === from) return '这条连线会形成环路，请改选目标。'
      for (const child of next.get(id) ?? []) reachable.add(child)
    }
  }
  return ''
}

// Dispatch order is observable. Editing a condition must not move the edge.
export function writeConnection(draft: GraphDraft, next?: GraphEdge, previous?: GraphEdge): GraphDraft {
  if (next && connectionIssue(draft, next, previous)) return draft
  if (!previous) return next ? { ...draft, edges: [...draft.edges, next] } : draft
  if (!draft.edges.includes(previous)) return draft
  return { ...draft, edges: next ? draft.edges.map(e => e === previous ? next : e) : draft.edges.filter(e => e !== previous) }
}
