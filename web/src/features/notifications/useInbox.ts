import { useEffect, useState } from 'react'
import { reason, type Client } from '../../api/client'
import type { NotificationInboxPage, NotificationInboxQuery } from '../../api/generated'
import type { Context } from '../account/Workspace'

type Result = { client: Client; scope: string; page?: NotificationInboxPage; error?: string }

// Periodic reads preserve the current list while a request is in flight.
// A different identity, filter, access check, reconnect or failed read must
// immediately drop the old list and counts.
export function useInbox(props: Context, q: NotificationInboxQuery) {
  const { client, account, interrupted, reconnect, generation, accessCheck } = props
  const [refresh, bump] = useState(0)
  const [result, set] = useState<Result>()
  const { source, level, state, workflowChoices } = q
  const scope = JSON.stringify([account.viewKey, generation, accessCheck, reconnect, source, level, state, workflowChoices, refresh])
  useEffect(() => {
    if (interrupted) { set(undefined); return }
    let revision = 0
    let timer = 0
    const load = async () => {
      const request = ++revision
      window.clearTimeout(timer)
      if (document.hidden) { set(undefined); return }
      try {
        const page = await client.call('notificationInbox', { source, level, state, workflowChoices })
        if (request === revision && !client.signal.aborted) set({ client, scope, page })
      } catch (err) {
        if (request === revision && !client.signal.aborted) set({ client, scope, error: reason(err) })
      }
      if (request === revision && !client.signal.aborted) timer = window.setTimeout(load, 15000)
    }
    void load()
    document.addEventListener('visibilitychange', load)
    return () => {
      revision++
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', load)
    }
  }, [client, interrupted, scope, source, level, state, workflowChoices])
  const current = !interrupted && result?.client === client && result.scope === scope ? result : undefined
  return { data: current?.page, error: current?.error, reload: () => bump(n => n + 1) }
}
