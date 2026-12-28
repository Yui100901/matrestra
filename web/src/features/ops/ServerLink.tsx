import { PageLink } from '../../patterns/Navigation'

export default function ServerLink({ id, tab = 'ops', run, label, newTab }: {
  id?: string; tab?: 'ops' | 'ssh'; run?: string; label: string; newTab?: boolean
}) {
  const params: Record<string, string> = {}
  if (id) {
    params.server = id
    params.tab = tab
    if (run) params.commandRun = run
  }
  return <PageLink to="servers" params={id ? params : undefined} label={label} newTab={newTab} />
}
