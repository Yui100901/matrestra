import { lazy } from 'react'
import { Alert, Button } from 'antd'
import type { Project } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import type { Context } from '../account/Workspace'
import { deliveryPanel, projectScope } from '../projects/projectSections'

const ProjectChains = lazy(() => import('./ProjectChains'))
const ProjectServices = lazy(() => import('./ProjectServices'))
const ProductDefinitions = lazy(() => import('./ProductDefinitions'))
const ProjectProtection = lazy(() => import('./ProjectProtection'))
const Artifacts = lazy(() => import('./Artifacts'))
const BuildRecord = lazy(() => import('./BuildRecord'))
const DeploymentDetail = lazy(() => import('./DeploymentDetail'))
const Hooks = lazy(() => import('./Hooks'))
const Migrations = lazy(() => import('./Migrations'))
const Repositories = lazy(() => import('./Repositories'))

export default function DeliveryFlow(props: Context & { project: Project; embedded?: boolean }) {
  const { client, project } = props
  const { params, navigate } = useNavigation()
  const { data, error, reload } = useQuery(client, 'deliveryOverview', { projectId: project.id, accessOnly: true })
  const panel = deliveryPanel(params)
  if (error) return <Alert type="warning" title="当前项目的交付信息不可用，请核对项目和权限。"
    action={<Button onClick={reload}>重新核对</Button>} />
  if (!data || data.projectId !== project.id) return <LoadState state="loading" />
  const artifacts = data.canReadArtifacts
  const matches = (key: string) => params.getAll(key).length === 1 && params.get('project') === project.id &&
    /^[A-Za-z0-9_.:-]{1,128}$/.test(params.get(key) ?? '')
  const scope = projectScope(params, project.id)
  const back = { ...scope, project: project.id, tab:'delivery', panel: scope.focusService && artifacts ? 'services' : 'chains' }
  if (panel === 'chains') return <ProjectChains key={project.id} {...props} canReadArtifacts={artifacts} />
  if (panel === 'services' && artifacts) return <ProjectServices key={project.id} client={client} project={project}
    canReadChains={props.account.scoped.includes('engine.read')} canCreateChains={props.account.permissions.includes('engine.create')}
    canCreateChecks={props.account.permissions.includes('services.create')}
    canCreateLogs={props.account.permissions.includes('logs.create')} />
  if (panel === 'artifacts' && artifacts && !params.has('artifact'))
    return <ProductDefinitions client={client} projectId={project.id} />
  if ((panel === 'outputs' || panel === 'artifacts' && matches('artifact')) && artifacts)
    return <Artifacts key={project.id + '/' + (params.get('artifact') || '')} context={props} project={project} id={params.get('artifact') || ''} />
  if (panel === 'repos' && (!params.has('repository') || matches('repository')))
    return <Repositories client={client} project={project} alias={params.get('repository') || ''} />
  if (panel === 'protection' && artifacts && props.account.scoped.includes('delivery.protect') &&
    (!params.has('service') || matches('service'))) return <ProjectProtection client={client} project={project}
    account={props.account} service={params.get('service') || undefined} />
  if (panel === 'hooks') return <Hooks client={client} project={project} />
  if (panel === 'migrations' && artifacts) return <Migrations {...props} />
  if (panel === 'builds' && data.canBuild && matches('build'))
    return <BuildRecord client={client} project={project} task={params.get('build')!} />
  if (panel === 'deploy' && artifacts && matches('deployment')) return <DeploymentDetail client={client}
    target={{ projectId:project.id, id:params.get('deployment')! }}
    close={() => navigate('/console/projects?' + new URLSearchParams(back), true)} />
  return <Alert type="warning" title="此项目链接已失效或当前账号未获授权。"
    action={<PageLink to="projects" params={back} label={back.panel === 'services' ? '返回服务' : '返回执行图'} />} />
}
