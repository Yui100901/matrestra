import type { GraphDraft, GraphRecord, PublishedGraph, RestoreGraph } from '../../api/generated'

// Published nodes are sorted by id. Preserve edge order and parameter order.
export function sameDraft(a: GraphDraft, b: GraphDraft) {
  const nodes = (d: GraphDraft) => (d.nodes ?? []).toSorted((x, y) => x.id < y.id ? -1 : x.id > y.id ? 1 : 0)
  return JSON.stringify(a.edges) === JSON.stringify(b.edges) && JSON.stringify(nodes(a)) === JSON.stringify(nodes(b))
}

export function restoreRequest(graph: GraphRecord, source: PublishedGraph, current?: GraphRecord): RestoreGraph | undefined {
  if (!current || !current.canRestore || !graph.canRestore || !source.available ||
    current.id !== graph.id || current.projectId !== graph.projectId || current.revision !== graph.revision ||
    current.latest !== graph.latest || !current.actions.includes('engine.edit') || !graph.actions.includes('engine.edit')) return
  const { version, digest } = source.release
  if (!version || version > graph.latest || source.plan.digest !== digest || !digest ||
    ![graph, current].every(g => g.versions.some(v => v.version === version && v.digest === digest)) ||
    sameDraft(current.draft, source.plan.draft)) return
  return { id: graph.id, projectId: graph.projectId, revision: graph.revision, latest: graph.latest, version, digest }
}
