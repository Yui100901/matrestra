import type { ReactNode } from 'react'
import { Alert, Button, Tabs } from 'antd'
import { BranchesOutlined, DeploymentUnitOutlined, SafetyCertificateOutlined, ImportOutlined, PlusOutlined } from '@ant-design/icons'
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
import s from '../../patterns/Fields.module.css'
import css from './Delivery.module.css'

const code = { repos: '项目仓库', builds: '构建配置', hooks: '变更触发' }
const deploy = { artifacts: '产物台账', deploy: '跨机部署' }
const panels = { ...code, ...deploy, releases: '生产审批', wizard: '项目向导', migrations: '作业迁移' }
const records = { build: 'builds', deployment: 'deploy', release: 'releases' }

export function deliveryPanel(params: URLSearchParams) {
  const explicit = params.getAll('panel')
  const inferred = Object.entries(records).filter(([key]) => params.has(key)).map(([, panel]) => panel)
  if (inferred.length > 1 || explicit.length > 1 || explicit[0] && inferred.length && explicit[0] !== inferred[0]) return ''
  const value = explicit[0] ?? inferred[0] ?? 'repos'
  return Object.hasOwn(panels, value) ? value : ''
}

export default function DeliveryFlow(props: Context & { project: Project }) {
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
  const available = inCode || panel === 'wizard' || (inDeploy || panel === 'migrations') && artifacts ||
    panel === 'releases' && data.canReadReleases
  const href = (key: string) => '/console/delivery?' + new URLSearchParams({ project: project.id, panel: key })
  function link(key: string, label: string, active: boolean, icon: ReactNode) {
    return <a href={href(key)} aria-label={label} aria-current={active ? 'page' : undefined} onClick={e => {
      if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
      e.preventDefault()
      if (!active) navigate(href(key))
    }}>{icon}<span>{label}</span></a>
  }
  function content() {
    if (!available) return <Alert type="warning" title={!panel ? '交付链接不明确，请重新选择任务。' :
      '当前项目未授权此项交付任务，请核对项目和权限。'} />
    const matches = (key: string) => params.getAll(key).length === 1 && params.get('project') === project.id &&
      /^[A-Za-z0-9_.:-]{1,128}$/.test(params.get(key) ?? '')
    if (panel === 'wizard') return <Wizard {...props} canReadArtifacts={artifacts} />
    if (panel === 'migrations') return <Migrations {...props} />
    if (panel === 'releases') {
      if (params.has('release') && !matches('release')) {
        return <Alert type="warning" title="请通过有权查看的项目和申请编号打开详情。" />
      }
      return <Releases client={client} project={project} canRollback={!!data?.canRollback} />
    }
    const tabs = inCode ? code : deploy
    const views: Record<string, ReactNode> = {
      repos: <Repositories client={client} project={project} />,
      builds: params.has('build') && (!data?.canBuild || !matches('build')) ?
        <Alert type="warning" title="请通过有权查看的项目和构建编号打开详情。" /> :
        <Builds client={client} project={project} task={params.get('build') ?? ''} />,
      hooks: <Hooks client={client} project={project} />,
      artifacts: <Artifacts client={client} project={project} />,
      deploy: <Deployments client={client} project={project} />,
    }
    return <Tabs activeKey={panel} destroyOnHidden tabBarGutter={16} onChange={key => navigate(href(key))}
      items={Object.entries(tabs).map(([key, label]) => ({ key, label, children: key === panel && views[key] }))} />
  }
  return <div className={s.stack}>
    <div className={css.tools}>
      <nav aria-label="交付任务" className={css.flow}>
        {link('repos', '代码与构建', inCode, <BranchesOutlined />)}
        {artifacts && link('artifacts', '产物与部署', inDeploy, <DeploymentUnitOutlined />)}
        {data.canReadReleases && link('releases', '生产审批', panel === 'releases', <SafetyCertificateOutlined />)}
      </nav>
      <div role="group" aria-label="项目操作" className={css.utilities}>
        {link('wizard', '项目向导', panel === 'wizard', <PlusOutlined />)}
        {artifacts && link('migrations', '作业迁移', panel === 'migrations', <ImportOutlined />)}
      </div>
    </div>
    {content()}
  </div>
}
