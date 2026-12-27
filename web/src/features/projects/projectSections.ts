// Task links may target one exact run. They never open a second entry for
// execution, approvals, host administration or a second project picker.
export const projectPanels = {
  chains: '执行图', services: '服务', artifacts: '产物', repos: '仓库',
  hooks: '变更触发', migrations: '作业迁移', builds: '构建记录', deploy: '部署记录',
}
const records: Record<string, string> = { build: 'builds', deployment: 'deploy', artifact: 'artifacts', repository: 'repos' }

export function deliveryPanel(params: URLSearchParams) {
  const explicit = params.getAll('panel')
  const inferred = Object.entries(records).filter(([key]) => params.has(key)).map(([, panel]) => panel)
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
  if (name === 'builds' || name === 'deploy') return 'chains'
  if (['resources', 'environments', 'migrations'].includes(name)) return 'overview'
  return name
}
