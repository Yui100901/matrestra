import { useEffect, useState } from 'react'
import type { Requests, Responses } from '../api/generated'
import { Client, Failure, reason } from '../api/client'

// For read-only POST endpoints with small JSON filters. A changed query
// must never display a late response from another object or space. The
// optional scope invalidates results locally without changing the API input.
export function useQuery<K extends keyof Requests>(client: Client, name: K, input: Requests[K], enabled = true, scope = '') {
  const key = JSON.stringify(input)
  const [version, change] = useState(0)
  // A background poll keeps the previous response only for this exact
  // client and query. A denial or other failure replaces it immediately.
  const [poll, tick] = useState(0)
  const [result, set] = useState<{
    client: Client; name: K; key: string; scope: string; version: number; data?: Responses[K]; error?: string; status?: number
  }>()
  useEffect(() => {
    if (!enabled) { set(undefined); return }
    let live = true
    const view = { client, name, key, scope, version }
    void client.call(name, key === undefined ? undefined as Requests[K] : JSON.parse(key)).then(
      data => { if (live && !client.signal.aborted) set({ ...view, data }) },
      err => { if (live && !client.signal.aborted) set({ ...view, error: reason(err), status: err instanceof Failure ? err.status : undefined }) },
    )
    return () => { live = false }
  }, [client, name, key, scope, version, enabled, poll])
  const visible = enabled && result?.client === client && result.name === name &&
    result.key === key && result.scope === scope && result.version === version
  return { data: visible ? result.data : undefined, error: visible ? result.error : undefined,
    denied: visible && result.status === 403, conflict: visible && result.status === 409,
    refresh: () => tick(n => n + 1),
    reload: () => change(n => n + 1) }
}
