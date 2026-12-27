import { PageLink, useNavigation } from '../../patterns/Navigation'

export function ProjectLink({ project, panel, label, extra }: {
  project: string; panel: string; label: string; extra?: Record<string, string>
}) {
  const { params } = useNavigation()
  const env = params.get('project') === project && params.getAll('environment').length === 1 && params.get('environment')
  const from = params.get('from')
  return <PageLink to="projects" label={label} params={{ project, tab: 'delivery', panel, ...extra,
    ...(env && { environment: env }), ...((from === 'scenes' || from === 'delivery') && { from }) }} />
}
