import type { GraphDraft, GraphInput, GraphNode, GraphPort, StepSpec } from '../../api/generated'
import { nodeOf } from '../engine/model.ts'

export const recipes = {
  BUILD_ONLY: '仅构建',
  BUILD_DISTRIBUTE: '构建并分发',
  HISTORY_DEPLOY: '仅部署历史产物',
} as const
export type Recipe = keyof typeof recipes
export type Selection = { recipe: Recipe, profile: string, repository: boolean, workspace?: boolean, target: string, product: string }

export function supported(steps: StepSpec[]) {
  const has = (type: string) => steps.some(s => s.type === type && s.version === 1)
  const shell = has('delivery.shell'), deploy = has('delivery.deploy')
  return { BUILD_ONLY: shell, BUILD_DISTRIBUTE: shell && deploy, HISTORY_DEPLOY: deploy }
}

// Produce an editable, dormant fragment. Neither this function nor append
// can assign permissions, publish a graph or turn on an entry.
export function fragment({ recipe, profile, repository, workspace, target, product }: Selection): GraphDraft {
  const build = recipe !== 'HISTORY_DEPLOY'
  const deploy = recipe !== 'BUILD_ONLY'
  const fields: GraphPort[] = []
  const nodes: GraphNode[] = [{ ...nodeOf('start', 'engine.start', 0, 0), parameters: fields }]
  const outputs: GraphPort[] = []
  const inputs: GraphInput[] = []
  if (build) {
    const bindings: GraphInput[] = profile ? [{ name: 'profile', value: profile }] : []
    if (workspace) {
      fields.push({ name: 'workspace', label: '历史工作目录', kind: 'artifact', required: true })
      bindings.push({ name: 'workspace', from: 'start', port: 'workspace' })
    } else if (repository) {
      fields.push({ name: 'repository', label: '仓库锁定版本', kind: 'repository', required: true })
      bindings.push({ name: 'repository', from: 'start', port: 'repository' })
    }
    nodes.push({ ...nodeOf('build', 'delivery.shell', 245, 0), inputs: bindings })
    outputs.push({ name: 'build', label: '构建标识', kind: 'text', required: true })
    inputs.push({ name: 'build', from: 'build', port: 'build' })
    if (!deploy && product) {
      outputs.push({ name: 'artifact', label: '所选产物', kind: 'artifact', required: false })
      inputs.push({ name: 'artifact', from: 'build', port: product })
    }
  } else fields.push({ name: 'artifact', label: '历史产物', kind: 'artifact', required: true })
  if (deploy) {
    nodes.push({ ...nodeOf('deploy', 'delivery.deploy', nodes.length * 245, 0), inputs: [
      ...(!build || product ? [{ name: 'artifact', from: build ? 'build' : 'start', port: build ? product : 'artifact' }] : []),
      ...(target ? [{ name: 'target', value: target }] : []),
    ] })
    outputs.push({ name: 'deployment', label: '部署记录', kind: 'text', required: true })
    inputs.push({ name: 'deployment', from: 'deploy', port: 'deployment' })
  }
  nodes.push({ ...nodeOf('end', 'engine.end', nodes.length * 245, 0), outputs, inputs })
  return { nodes, edges: nodes.slice(1).map((n, i) => ({ from: nodes[i]!.id, to: n.id })) }
}
