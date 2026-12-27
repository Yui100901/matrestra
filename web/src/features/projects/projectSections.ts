// Record links require an explicit parent. Only a safe section can be
// forwarded while the user picks a project on the collection page.
export const projectPanels = {
  chains: '执行链', services: '项目服务', repos: '仓库', hosts: '服务器', builds: '构建',
  artifacts: '产物与部署', deploy: '跨机部署', releases: '生产审批', hooks: '变更触发',
  wizard: '项目向导', migrations: '作业迁移',
}

const records: Record<string, string> = { build: 'builds', deployment: 'deploy', release: 'releases', artifact: 'artifacts', repository: 'repos' }

export function deliveryPanel(params: URLSearchParams) {
  const explicit = params.getAll('panel')
  const inferred = Object.entries(records).filter(([key]) => params.has(key)).map(([, panel]) => panel)
  if (inferred.length > 1 || explicit.length > 1 || explicit[0] && inferred.length && explicit[0] !== inferred[0]) return ''
  const value = explicit[0] ?? inferred[0] ?? 'repos'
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
  if (name === 'deploy' || name === 'releases') return 'artifacts'
  return name
}
