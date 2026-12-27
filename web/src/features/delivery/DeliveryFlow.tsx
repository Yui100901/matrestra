import { lazy, type ReactNode } from 'react'
import { Alert, Button, Tabs } from 'antd'
import type { Project } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import type { Context } from '../account/Workspace'
import Artifacts from './Artifacts'
import Builds from './Builds'
import Deployments from './Deployments'
import Hooks from './Hooks'
import Migrations from './Migrations'
import Releases from './Releases'
import Repositories from './Repositories'
import Wizard from './Wizard'
import { deliveryPanel } from '../projects/projectSections'

const ProjectChains = lazy(() => import('./ProjectChains'))
const ProjectServices = lazy(() => import('./ProjectServices'))
const DeliveryHosts = lazy(() => import('./DeliveryHosts'))
const code = { repos: '项目仓库', hooks: '变更触发' }
const deploy = { artifacts: '产物台账', deploy: '跨机部署' }

export default function DeliveryFlow(props: Context & { project: Project; embedded?: boolean }) {
  const { client, project } = props
  const { params, navigate } = useNavigation()
  const { data, error, reload } = useQuery(client, 'deliveryOverview', { projectId: project.id, accessOnly: true })
  const panel = deliveryPanel(params)
  if (error) return <Alert type="warning" title="当前项目的交付信息不可用，请核对项目和权限。"
    action={<Button onClick={reload}>重新核对</Button>} />
  if (!data || data.projectId !== project.id) return <LoadState state="loading" />
  const artifacts = data.canReadArtifacts
  const inCode = Object.hasOwn(code, panel)
  const inDeploy = Object.hasOwn(deploy, panel)
  const available = inCode || panel === 'chains' || panel === 'hosts' || panel === 'builds' || panel === 'wizard' ||
    (inDeploy || panel === 'migrations' || panel === 'services') && artifacts ||
    panel === 'releases' && data.canReadReleases
  function open(key: string) {
    const q = new URLSearchParams(params)
    for (const name of [...q.keys()]) {
      if (!['project', 'tab', 'environment', 'from'].includes(name)) q.delete(name)
    }
    q.set('panel', key)
    navigate('/console/projects?' + q)
  }
  if (!available) return <Alert type="warning" title={!panel ? '交付链接不明确，请重新选择任务。' :
    '当前项目未授权此项交付任务，请核对项目和权限。'} />
  const matches = (key: string) => params.getAll(key).length === 1 && params.get('project') === project.id &&
    /^[A-Za-z0-9_.:-]{1,128}$/.test(params.get(key) ?? '')
  if (panel === 'chains') return <ProjectChains key={project.id} {...props} canReadArtifacts={artifacts} />
  if (panel === 'services') return <ProjectServices key={project.id} client={client} project={project} canCreateLogs={props.account.permissions.includes('logs.create')} />
  if (panel === 'hosts') return <DeliveryHosts key={project.id} client={client} project={project} />
  if (panel === 'wizard') return <Wizard {...props} canReadArtifacts={artifacts} />
  if (panel === 'migrations') return <Migrations {...props} />
  if (panel === 'repos' && params.has('repository') && !matches('repository') ||
      panel === 'artifacts' && params.has('artifact') && !matches('artifact')) {
    return <Alert type="warning" title="链接中的仓库或产物编号不明确，请重新选择。" />
  }
  const views: Record<string, ReactNode> = {
    repos: <Repositories client={client} project={project} alias={params.get('repository') || ''} />,
    builds: params.has('build') && (!data?.canBuild || !matches('build')) ?
      <Alert type="warning" title="请通过有权查看的项目和构建编号打开详情。" /> :
      <Builds client={client} project={project} task={params.get('build') ?? ''} />,
    hooks: <Hooks client={client} project={project} />,
    releases: params.has('release') && !matches('release') ?
      <Alert type="warning" title="请通过有权查看的项目和申请编号打开详情。" /> :
      <Releases client={client} project={project} canRollback={!!data.canRollback} />,
    artifacts: <Artifacts key={params.get('artifact')} client={client} project={project} id={params.get('artifact') || ''} />,
    deploy: <Deployments client={client} project={project} />,
  }
  if (panel === 'builds') return views.builds
  const tabs = inCode ? code : { ...deploy, ...(data.canReadReleases && { releases: '生产审批' }) }
  return <Tabs activeKey={panel} destroyOnHidden tabBarGutter={22} onChange={open}
    items={Object.entries(tabs).map(([key, label]) => ({ key, label, children: key === panel && views[key] }))} />
}
