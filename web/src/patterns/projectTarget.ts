import { useLayoutEffect, useState } from 'react'
import type { Project } from '../api/generated'
import { useNavigation } from './Navigation'

// An absent parameter permits the normal first visit. An empty parameter
// deliberately survives reload: the user must reselect, never default to A.
type Target = string | undefined | null

function write(params: URLSearchParams, id: Target, environment = '') {
  for (const key of ['chain', 'targetId', 'profileId', 'service']) params.delete(key)
  params.delete('repository')
  params.delete('artifact')
  params.delete('scene')
  params.delete('build')
  params.delete('deployment')
  params.delete('release')
  params.delete('operation')
  params.delete('environment')
  if (id === undefined) params.delete('project')
  else params.set('project', id ?? '')
  if (id && environment) params.set('environment', environment)
}

export function useProjectTarget(requireProject = false) {
  const { workspace, params, replaceQuery } = useNavigation()
  const [target, change] = useState<Target>(() => {
    const values = params.getAll('project')
    if (!values.length) return requireProject ? null : workspace.project
    if (values.length !== 1 || !values[0]?.trim() || values[0].trim() !== values[0]) return null
    return values[0]
  })
  useLayoutEffect(() => {
    if (target != null) return
    workspace.project = target
    if (target === null && !params.has('project')) replaceQuery(query => write(query, null))
  }, [workspace, params, replaceQuery, target])

  function select(id: Target, environment = '') {
    replaceQuery(query => write(query, id, environment))
    change(id)
  }
  return [target, select] as const
}

// Call only with the receiving module's authorized detail. A list default,
// a stale response and a link to an unreadable object are not choices.
export function useProjectAddress(target: Target, project: Project | undefined, unavailable: boolean) {
  const { workspace, replaceQuery } = useNavigation()
  const verified = !!target && target === project?.id && !project.retired
  useLayoutEffect(() => {
    if (!target) return
    workspace.project = verified ? target : null
    if (verified || unavailable) replaceQuery(params => {
      // Preserve an explicit deep link's own environment or build. Never
      // attach an orphaned build to a newly inherited project.
      if (!params.get('project')) write(params, verified ? target : null)
    })
  }, [workspace, replaceQuery, target, verified, unavailable])
}
