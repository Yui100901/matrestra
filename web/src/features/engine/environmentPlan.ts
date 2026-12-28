import type { GraphDraft, GraphEnvironmentPreview, GraphEnvironmentQuery, GraphEnvironmentSource, GraphNode, GraphValue } from '../../api/generated'
import type { ChainScope } from './ProjectScope'
import { fromEntry, projectPlan, resolvedDelivery } from './projectPlan.ts'
import { imagePlan } from './dockerSteps.ts'

export function environmentQuery(node: GraphNode, projectId: string, sources: GraphEnvironmentSource[], environment?: string): GraphEnvironmentQuery {
  // Omit defaults, labels, options and all manually supplied values.
  const parameters = node.parameters?.filter(v => v.setting).map(({ name, kind, setting }) =>
    ({ name, kind, setting, label: '', required: false }))
  return { projectId, sources, parameters, environment }
}

export function environmentReviewPlan(draft: GraphDraft | undefined, projectId: string, project?: ChainScope,
  entry?: GraphNode, inputs: GraphValue[] = []) {
  return (draft?.nodes ?? []).flatMap(node => {
    if (!draft || !node.environment?.length || node.type !== 'engine.start' || entry && entry.id !== node.id) return []
    const nodes = fromEntry(draft, node.id)
    const environments = new Set<string>()
    if (project && project.id === projectId) {
      for (const { profile, target } of projectPlan(resolvedDelivery(nodes, node, inputs), project)) {
        const machine = profile?.machine ?? target?.machine
        if (machine?.environment) environments.add(machine.environment)
      }
      for (const { node: step, host } of imagePlan(nodes, project)) {
        if (step.type !== 'containers.compose' || !host) continue
        const target = project.targets.find(v => v.id === host.targetId && v.revision === host.revision)
        if (target?.machine.environment) environments.add(target.machine.environment)
      }
    }
    const sources = node.environment
    if (!environments.size) environments.add('')
    return [...environments].map(environment => ({
      entry: node.id, query: environmentQuery(node, projectId, sources, environment || undefined),
    }))
  })
}

export function layerOrder(result: GraphEnvironmentPreview) {
  const latest = new Map<string, number>()
  result.layers.forEach((layer, index) => layer.keys.forEach(key => latest.set(key, index)))
  let cursor = 0
  return result.layers.map((layer, index) => ({
    ...layer, source: layer.kind === 'file' || layer.kind === 'set' ? result.sources[cursor++] : undefined,
    effective: layer.keys.filter(key => latest.get(key) === index),
    superseded: layer.keys.filter(key => latest.get(key) !== index),
  }))
}

export function moveLayer(sources: GraphEnvironmentSource[], from: number, to: number) {
  const value = sources[from]
  if (!value || to < 0 || to >= sources.length) return sources
  const next = [...sources]
  next.splice(from, 1)
  next.splice(to, 0, value)
  return next
}

// The sealed member index is only useful to the server.
export function displayNode(node: GraphNode) {
  return JSON.stringify(node, (name, value) => name === 'reference' ? undefined : value, 2)
}
