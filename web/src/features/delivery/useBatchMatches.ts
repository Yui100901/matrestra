import { useEffect, useState } from 'react'
import type { Client } from '../../api/client'
import { Failure, reason } from '../../api/client'

type Load<T> = (client: Client, scope: string, keys: string[]) => Promise<Array<[string, T]>>

// Many service cards may share the same URL or target. Keep one read in
// flight and never show a previous user's or project's cached matches.
export function useBatchMatches<T>(client: Client, scope: string, values: string[], load: Load<T>) {
  const key = JSON.stringify([...new Set(values)])
  const [version, change] = useState(0)
  const [result, set] = useState<{
    client: Client; scope: string; key: string; version: number
    matches?: ReadonlyMap<string, T[]>; error?: string
  }>()
  useEffect(() => {
    if (key === '[]') { set(undefined); return }
    let live = true
    const view = { client, scope, key, version }
    const read = async () => {
      const keys: string[] = JSON.parse(key)
      const matches = new Map<string, T[]>()
      for (let offset = 0; offset < keys.length; offset += 128) {
        const batch = keys.slice(offset, offset + 128)
        const rows = await load(client, scope, batch)
        if (!live || client.signal.aborted) return
        for (const [id, value] of rows) {
          const items = matches.get(id) ?? []
          items.push(value)
          matches.set(id, items)
        }
      }
      set({ ...view, matches })
    }
    void read().catch(error => {
      if (!live || client.signal.aborted) return
      set({ ...view, error: error instanceof Failure && error.status === 403 ? undefined : reason(error) })
    })
    return () => { live = false }
  }, [client, scope, key, version, load])
  const current = result?.client === client && result.scope === scope && result.key === key && result.version === version
  return {
    matches: current ? result.matches : undefined, error: current ? result.error : undefined,
    reload: () => change(v => v + 1),
  }
}
