import { useEffect, useState } from 'react'
import type { Requests, Responses } from '../api/generated'
import { Client, Failure, reason } from '../api/client'

// For read-only POST endpoints with small JSON filters. A changed query
// must never display a late response from another object or space.
export function useQuery<K extends keyof Requests>(client: Client, name: K, input: Requests[K], enabled = true) {
  const key = JSON.stringify(input)
  const [version, change] = useState(0)
  const [result, set] = useState<{
    client: Client; name: K; key: string; version: number; data?: Responses[K]; error?: string; denied?: boolean
  }>()
  useEffect(() => {
    if (!enabled) { set(undefined); return }
    let live = true
    const view = { client, name, key, version }
    void client.call(name, key === undefined ? undefined as Requests[K] : JSON.parse(key)).then(
      data => { if (live && !client.signal.aborted) set({ ...view, data }) },
      err => { if (live && !client.signal.aborted) set({ ...view, error: reason(err), denied: err instanceof Failure && err.status === 403 }) },
    )
    return () => { live = false }
  }, [client, name, key, version, enabled])
  const visible = enabled && result?.client === client && result.name === name && result.key === key && result.version === version
  return { data: visible ? result.data : undefined, error: visible ? result.error : undefined,
    denied: visible && !!result.denied,
    reload: () => change(n => n + 1) }
}
