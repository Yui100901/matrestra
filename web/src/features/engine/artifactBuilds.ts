import type { Artifact, BuildProduct, GraphNode, GraphPort, GraphValue, RuleSpec, ArtifactBinding } from '../../api/generated'

export const sameProduct = (a: BuildProduct, b: BuildProduct) =>
  a.name === b.name && a.kind === b.kind && a.path === b.path

export function deployInputs(entry: GraphNode, nodes: GraphNode[]) {
  return (entry.parameters ?? []).filter(p => p.kind === 'artifact' && !p.setting && p.default == null &&
    (!p.overrides?.length || p.overrides.includes('MANUAL')) &&
    nodes.some(n => n.type === 'delivery.deploy' && n.inputs?.some(i =>
      i.name === 'artifact' && i.from === entry.id && i.port === p.name)))
}

export type ProductInput = GraphPort & { product: BuildProduct }

export function matchBuild(ports: ProductInput[], candidates: Artifact[], projectId: string, runId: string) {
  return ports.map(port => {
    const items = candidates.filter(v => v.projectId === projectId && v.runId === runId && sameProduct(port.product, v.product))
    return { port, items, id: items.length === 1 ? items[0]?.id : undefined }
  })
}

// Replacing a previous automatic match must never replace a user's correction.
// An unresolved entry is cleared only if the previous automatic ID still owns it.
export function fillBuild(inputs: GraphValue[], matches: ReturnType<typeof matchBuild>, prior: GraphValue[]) {
  const owned = matches.filter(m => {
    const original = inputs.find(v => v.name === m.port.name)
    return !original || prior.some(v => v.name === original.name && v.value === original.value)
  })
  const filled = owned.flatMap(m => m.id ? [{ name: m.port.name, value: m.id }] : [])
  return { filled, inputs: [...inputs.filter(v => !owned.some(m => m.port.name === v.name)), ...filled] }
}

export const mappings = (rule: RuleSpec) => rule.artifact ? [rule.artifact] : rule.artifacts ?? []
export const encodeMappings = (items: ArtifactBinding[]) => ({
  artifact: items.length === 1 ? items[0] : undefined, artifacts: items.length > 1 ? items : undefined,
})
