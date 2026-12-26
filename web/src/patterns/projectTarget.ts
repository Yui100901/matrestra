import { useLayoutEffect, useState } from 'react'
import { useNavigation } from './Navigation'

// Only an explicit choice travels to another module. Undefined permits a
// page's normal first visit. Null means a target was lost or ambiguous and
// must not be replaced by the first visible project.
type Target = string | undefined | null

export function useProjectTarget() {
  const { workspace } = useNavigation()
  const [target, change] = useState<Target>(() => {
    const values = new URLSearchParams(location.search).getAll('project')
    if (!values.length) return workspace.project
    if (values.length !== 1 || !values[0]?.trim() || values[0].trim() !== values[0]) return null
    return values[0]
  })
  useLayoutEffect(() => { workspace.project = target }, [workspace, target])

  function select(id: Target, environment = '') {
    const url = new URL(location.href)
    url.searchParams.delete('build')
    url.searchParams.delete('deployment')
    url.searchParams.delete('environment')
    if (id) url.searchParams.set('project', id)
    else url.searchParams.delete('project')
    if (id && environment) url.searchParams.set('environment', environment)
    history.replaceState(history.state, '', url)
    change(id)
  }
  return [target, select] as const
}
