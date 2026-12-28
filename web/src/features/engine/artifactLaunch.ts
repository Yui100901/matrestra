import type { Artifact, ArtifactInput, ArtifactStart, GraphRecord, GraphValue, PublishedGraph } from '../../api/generated'
import { sameProduct } from './artifactBuilds.ts'

export type ArtifactLaunch = { artifact: Artifact; choice: ArtifactInput }

export function currentChoice(v: ArtifactLaunch, graph: GraphRecord) {
  const { artifact, choice } = v
  return graph.id === choice.id && graph.latest === choice.version && graph.projectId === artifact.projectId &&
    graph.actions.includes('engine.run') && graph.versions.some(row => row.version === choice.version && row.digest === choice.digest)
}

export function sourceRequest({ artifact, choice }: ArtifactLaunch, version: PublishedGraph, entry: string, inputs: GraphValue[]): ArtifactStart | undefined {
  const port = version.plan.draft.nodes.find(n => n.type === 'engine.start' && n.id === entry && n.sources?.includes('MANUAL'))
    ?.parameters?.find(p => p.name === choice.parameter)
  const provided = inputs.filter(i => i.name === choice.parameter)
  if (!version.available || version.plan.digest !== choice.digest || version.release.digest !== choice.digest ||
    version.release.version !== choice.version || choice.entry !== entry || !port || port.kind !== 'artifact' ||
    port.setting || port.product && !sameProduct(port.product, artifact.product) ||
    port.overrides?.length && !port.overrides.includes('MANUAL') ||
    provided.length !== 1 || provided[0]!.value !== artifact.id) return
  return { projectId: artifact.projectId, id: artifact.id, digest: artifact.digest, plan: choice.digest, parameter: choice.parameter }
}

// Other helpers may fill sibling fields. The selected source remains fixed.
export function sourceInputs(preset: ArtifactLaunch | undefined, next: GraphValue[]) {
  if (!preset) return next
  return [{ name: preset.choice.parameter, value: preset.artifact.id }, ...next.filter(v => v.name !== preset.choice.parameter)]
}
