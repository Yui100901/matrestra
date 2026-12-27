import { useCallback, useEffect, useRef, useState } from 'react'
import type { Requests, Responses } from '../api/generated'
import { Client, reason } from '../api/client'

type Query = { [K in keyof Requests]: Requests[K] extends undefined ? K : never }[keyof Requests]

// Changing scope immediately hides old data. A new refreshKey within
// that scope requests a fresh read without tearing down the current form.
export function useRead<K extends Query>(client: Client, key: K, enabled = true, scope = '', refreshKey?: number) {
  const [result, set] = useState<{
    client: Client; key: K; scope: string; data?: Responses[K]; error?: string
  }>()
  const version = useRef(0)
  const currentScope = useRef(scope)
  const reload = useCallback(async () => {
    const request = ++version.current
    // A mutation started before an outage can finish afterwards. Its refresh
    // starts on the current connection, regardless of when it was scheduled.
    const started = currentScope.current
    if (!enabled) { set(undefined); return }
    try {
      const data = await client.call(key, undefined)
      if (request !== version.current || client.signal.aborted) return
      set({ client, key, scope: started, data })
    } catch (err) {
      if (request === version.current && !client.signal.aborted) {
        set({ client, key, scope: started, error: reason(err) })
      }
    }
  }, [client, key, enabled])
  useEffect(() => {
    currentScope.current = scope
    void reload()
    return () => { version.current++ }
  }, [reload, scope, refreshKey])
  // Never expose pre-outage data between restoring a session and receiving
  // fresh results. Ordinary refreshes within one connection keep their data.
  const current = enabled && result?.client === client && result.key === key && result.scope === scope
  return { data: current ? result.data : undefined, error: current ? result.error ?? '' : '', reload }
}
