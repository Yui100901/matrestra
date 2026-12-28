import type { DeployTarget, GraphNode, GraphServiceStart, GraphValue } from '../../api/generated'

export type ServiceLaunch = {
  graph: string; entry: string; version: number; service: string; target: GraphServiceStart
}

// A service link can be bookmarked. A partial, stale or ambiguous selection
// must never open the normal launch form with the first manual entry.
export function serviceLaunch(params: URLSearchParams, projectId: string): ServiceLaunch | false | undefined {
  if (!params.has('serviceEntry') && !params.has('entryTarget') &&
    !(params.get('view') === 'history' && params.has('version'))) return
  const allowed = ['project', 'tab', 'panel', 'environment', 'from', 'focusService', 'chain', 'view', 'version', 'serviceEntry', 'entryTarget']
  if ([...params.keys()].some(key => !allowed.includes(key) || params.getAll(key).length !== 1) ||
    params.get('project') !== projectId || params.get('view') !== 'history' || params.get('panel') !== 'chains') return false
  const graph = params.get('chain') ?? '', entry = params.get('serviceEntry') ?? '', service = params.get('focusService') ?? ''
  const pin = /^([A-Z2-7]{26})@([1-9]\d*)$/.exec(params.get('entryTarget') ?? '')
  const version = params.get('version') ?? ''
  if (!pin || !Number.isSafeInteger(Number(pin[2])) || !/^[A-Z2-7]{26}$/.test(graph) ||
    !/^[A-Za-z_][A-Za-z0-9_-]{0,63}$/.test(entry) || !/^[a-z][a-z0-9_]{0,39}$/.test(service) ||
    !/^[1-9]\d*$/.test(version) || !Number.isSafeInteger(Number(version))) return false
  return { graph, entry, service, version: Number(version), target: { projectId, targetId: pin[1]!, revision: Number(pin[2]) } }
}

export function matchesService(launch: ServiceLaunch, targets: DeployTarget[], nodes: GraphNode[],
  entry: GraphNode, inputs: GraphValue[]) {
  const { projectId, targetId, revision } = launch.target
  if (launch.entry !== entry.id || !targets.some(v => v.projectId === projectId && v.id === targetId &&
    v.revision === revision && v.service === launch.service)) return false
  const pin = targetId + '@' + revision
  let match = false
  for (const node of nodes) {
    if (node.type !== 'delivery.deploy') continue
    const target = node.inputs?.find(i => i.name === 'target')
    if (!target) continue
    if (target.value === pin) match = true
    if (target.from === entry.id && entry.parameters?.some(p =>
      p.name === target.port && p.kind === 'text' && !p.setting && p.default === pin)) {
      if (inputs.some(v => v.name === target.port && v.value !== pin)) return false
      match = true
    }
  }
  return match
}
