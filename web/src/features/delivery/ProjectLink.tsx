import { PageLink, useNavigation } from '../../patterns/Navigation'
import { projectScope } from '../projects/projectSections'

export function ProjectLink({ project, panel, label, extra, service }: {
  project: string; panel: string; label: string; extra?: Record<string, string>; service?: string
}) {
  const { params } = useNavigation()
  return <PageLink to="projects" label={label} params={{ project, tab: 'delivery', panel,
    ...projectScope(params, project), ...(service && { focusService: service }), ...extra }} />
}
