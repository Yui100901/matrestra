import { ProjectLink } from './ProjectLink'
import { PageLink, useNavigation } from '../../patterns/Navigation'

export function useDeliveryScope(project: string) {
  const { params } = useNavigation()
  const env = params.get('project') === project && params.getAll('environment').length === 1 && params.get('environment')
  return { project, ...(env && { environment: env }) }
}

const panels = { repos: '项目仓库' }
export function DeliveryLink({ project, panel }: { project: string; panel: keyof typeof panels }) {
  return <ProjectLink project={project} panel={panel} label={'前往' + panels[panel]} />
}

const checks = {
  git_sources: { panel: 'repos', label: '可信 Git 来源' },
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
