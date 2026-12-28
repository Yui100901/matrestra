// Task links may target one exact run. They never open a second entry for
// execution, approvals, host administration or a second project picker.
export const projectPanels = {
  chains: '执行图', services: '服务', artifacts: '产物', repos: '仓库',
  protection: '数据保护', outputs: '构建产物记录', hooks: '变更触发', migrations: '作业迁移', builds: '构建记录', deploy: '部署记录',
}
const records: Record<string, string> = { build: 'builds', deployment: 'deploy', artifact: 'artifacts', repository: 'repos' }

export function deliveryPanel(params: URLSearchParams) {
  const explicit = params.getAll('panel')
  // Image rebuild links carry a preselected input, not a second detail page.
  const rebuild = explicit[0] === 'chains' && params.getAll('recipe').length === 1 &&
    params.get('recipe') === 'BUILD_IMAGE' && params.getAll('artifact').length === 1 &&
    /^[A-Z2-7]{26}$/.test(params.get('artifact')!)
  const inferred = Object.entries(records).filter(([key]) => params.has(key) && !(rebuild && key === 'artifact')).map(([, panel]) => panel)
  if (params.has('release') || inferred.length > 1 || explicit.length > 1 ||
      explicit[0] && inferred.length && explicit[0] !== inferred[0]) return ''
  const value = explicit[0] ?? inferred[0] ?? 'chains'
  if (['builds','deploy'].includes(value) && !inferred.length) return ''
  return Object.hasOwn(projectPanels, value) ? value as keyof typeof projectPanels : ''
}

export function requestedSection(params: URLSearchParams) {
  if (!params.has('tab') && !params.has('panel')) return
  if (params.getAll('tab').length !== 1 || params.get('tab') !== 'delivery' ||
      [...params.keys()].some(key => key !== 'tab' && key !== 'panel' && key !== 'from')) return ''
  return deliveryPanel(params)
}

export function mainSection(name: string) {
  if (name === 'hooks') return 'repos'
  if (name === 'builds' || name === 'deploy' || name === 'outputs') return 'chains'
  if (['resources', 'environments', 'migrations', 'protection'].includes(name)) return 'overview'
  return name
}

// Only carry stable context within this exact project. Execution, edit and
// approval parameters must never follow a switch of section or environment.
export function projectScope(params: URLSearchParams, project?: string) {
  const scope: Record<string, string> = {}
  if (!project || params.getAll('project').length !== 1 || params.get('project') !== project) return scope
  const single = (key: string) => params.getAll(key).length === 1 ? params.get(key) : null
  const from = single('from')
  const service = single('focusService')
  const environment = single('environment')
  if (environment) scope.environment = environment
  if (from === 'scenes' || from === 'delivery') scope.from = from
  if (service && /^[a-z][a-z0-9_]{0,39}$/.test(service)) scope.focusService = service
  return scope
}
