import { useRef, useState } from 'react'
import type { RepoPage, TargetPage } from '../../api/generated'
import type { ChainScope } from '../engine/ProjectScope'
import type { ResourceRequest } from './ChainResourcePage'

type Refresh<T> = { original: T; updated: T }

// Refresh the affected selectors without invalidating the query that owns the
// chain form. A manual reload or a project change supersedes this local copy.
export function useChainResources(visit: string, source?: RepoPage, deployments?: TargetPage) {
  const [repos, setSources] = useState<Refresh<RepoPage>>()
  const [targets, setTargets] = useState<Refresh<TargetPage>>()
  const [active, show] = useState<{ visit: string; request: ResourceRequest }>()
  const trigger = useRef<HTMLElement | null>(null)
  const repository = repos && repos.original === source ? repos.updated : source
  const page = targets && targets.original === deployments ? targets.updated : deployments

  function enter(request: ResourceRequest) {
    trigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    show({ visit, request })
  }

  function cancel() {
    show(undefined)
    const button = trigger.current
    requestAnimationFrame(() => { if (button?.isConnected) button.focus() })
  }

  const addRepository: ChainScope['addRepository'] = visit && source && repository?.canManage ?
    (select, later) => enter({ kind: 'repository', deferred: !!later, saved: (updated, lock) => {
      setSources({ original: source, updated })
      if (lock) select(lock)
      else later?.()
      cancel()
    } }) : undefined
  const addService: ChainScope['addService'] = visit && deployments && page?.canConfigure ?
    select => enter({ kind: 'service', saved: (updated, target) => {
      setTargets({ original: deployments, updated })
      select(target)
      cancel()
    } }) : undefined
  return { addRepository, addService, repository, page, request: active?.visit === visit ? active.request : undefined, cancel }
}
