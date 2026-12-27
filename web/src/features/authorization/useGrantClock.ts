import { useEffect, useState } from 'react'
import type { Authorization } from '../../api/generated'
import { nextChange } from './limitStatus'

// Changes at a time boundary do not emit a directory revision. Refresh
// once for the next boundary instead of polling or waiting for user input.
export function useGrantClock(data: Authorization | undefined, me: string, end: number, reload: () => void) {
  const [tick, update] = useState(0)
  const now = Date.now()
  // The delegation list must also update every other visible member's limits.
  const limits = me ? data?.limits.filter(l => l.memberId === me) : data?.limits
  let next = nextChange(limits ?? [], now, end)
  for (const entries of [data?.bindings, data?.groups]) {
    for (const item of entries ?? []) {
      if ('revoked' in item && item.revoked) continue
      if (item.startsAt > now) next = Math.min(next, item.startsAt)
      if (item.endsAt > now) next = Math.min(next, item.endsAt)
    }
  }
  useEffect(() => {
    if (!Number.isFinite(next)) return
    const timer = window.setTimeout(() => {
      update(n => n + 1)
      if (Date.now() >= next) reload()
    }, Math.max(1, Math.min(next - Date.now(), 2_147_483_647)))
    return () => window.clearTimeout(timer)
  }, [next, reload, tick])
  return now
}
