import { ProjectLink } from './ProjectLink'
import type { ProjectDetail } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'

export function useDeliveryScope(project: string) {
  const { params } = useNavigation()
  const env = params.get('project') === project && params.getAll('environment').length === 1 && params.get('environment')
  return { project, ...(env && { environment: env }) }
}

const panels = { repos: '项目仓库', builds: '构建配置', wizard: '项目向导', artifacts: '产物台账', deploy: '跨机部署' }
export function DeliveryLink({ project, panel }: { project: string; panel: keyof typeof panels }) {
  const { params } = useNavigation()
  const scope = useDeliveryScope(project)
  if (params.get('tab') === 'delivery') return <ProjectLink project={project} panel={panel} label={'前往' + panels[panel]} />
  return <PageLink to="delivery" params={{ ...scope, panel }} label={'前往' + panels[panel]} />
}

const checks = {
  git_sources: { panel: 'repos', label: '可信 Git 来源' },
  build_hosts: { panel: 'builds', label: '构建主机策略' },
  deploy_hosts: { panel: 'deploy', label: '部署主机策略' },
}
export function DeliveryCheck({ project, check }: { project: string; check: keyof typeof checks }) {
  const { links, replaceQuery } = useNavigation()
  const { panel, label } = checks[check]
  if (!links.some(v => v.id === 'modules')) {
    return <span>请向平台管理员申请核对{label}，无需提供配置值或凭据。</span>
  }
  return <PageLink to="modules" params={{ module: 'delivery', check }} label="查看模块自检" onVisit={() => {
    // The first authorized project can be implicit. Pin this visit before
    // leaving, preserving any open record without forwarding it to modules.
    replaceQuery(params => {
      params.set('project', project)
      params.set('panel', panel)
    })
  }} />
}

export function ServerSetup({ detail, purpose }: { detail: ProjectDetail; purpose: '构建' | '部署' }) {
  const project = detail.project.id
  return <NextStep kind="required" message={
    (!detail.environments.length ? '先创建项目环境。' : '尚无可用于自动化的服务器引用。') +
    '在项目服务器中选择或登记服务器，核验 SSH 后启用' + purpose + '用途。'}
    action={<>
      <ProjectLink project={project} panel="hosts" label="接入项目服务器" />
      <PageLink to="projects" params={{ project, from: 'delivery' }} label="前往项目工作台" />
      <PageLink to="nodes" label="查看节点清单" />
      <PageLink to="ssh" label="核对 SSH 接入" />
      <DeliveryCheck project={project} check={purpose === '构建' ? 'build_hosts' : 'deploy_hosts'} />
    </>} />
}
