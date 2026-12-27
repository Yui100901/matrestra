import { PageLink, useNavigation } from '../../patterns/Navigation'

// Some minimal console assemblies expose server SSH and operations through
// inventory only. Prefer the dedicated server workspace whenever available.
export default function ServerLink({ id, tab = 'ops', run, label, newTab }: {
  id?: string; tab?: 'ops' | 'ssh'; run?: string; label: string; newTab?: boolean
}) {
  const { links } = useNavigation()
  const dedicated = links.some(v => v.id === 'servers')
  const params: Record<string, string> = {}
  if (id) {
    if (dedicated) { params.server = id; params.tab = tab }
    else params.node = id
    if (run) params.commandRun = run
  }
  return <PageLink to={dedicated ? 'servers' : 'nodes'} params={id ? params : undefined} label={label} newTab={newTab} />
}
