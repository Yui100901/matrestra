import { useEffect, useState } from 'react'
import { reason, type Client } from '../../api/client'
import type { ResourceResults } from '../../api/generated'

export const pageSize = 10

type Result = { key: string; data?: ResourceResults; error?: string }

// Associate both results and failures with an exact input. A different query
// must never be able to open a stale result during the debounce interval.
export function useResourceSearch(client: Client, keyword: string, kind: string, offset: number) {
  const [revision, set] = useState(0)
  const [value, received] = useState<Result>()
  const key = JSON.stringify([keyword, kind, offset, revision])
  useEffect(() => {
    received(undefined)
    if (!keyword) return
    const controller = new AbortController()
    const signal = controller.signal
    const timer = window.setTimeout(async () => {
      try {
        const data = await client.call('resourceSearch', { keyword, kind, offset, limit: pageSize }, undefined, signal)
        if (!signal.aborted && !client.signal.aborted) received({ key, data })
      } catch (error) {
        if (!signal.aborted && !client.signal.aborted) received({ key, error: reason(error) })
      }
    }, 220)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [client, keyword, kind, offset, key])
  const current = value?.key === key ? value : undefined
  return { ...current, loading: !!keyword && !current, retry: () => set(v => v + 1) }
}
