import { useEffect, useState } from 'react'
import type { Binding, Limit } from '../../api/generated'
import { nextChange } from './limitStatus'

export function useRecordClock(limits: Limit[] | undefined, end: string | undefined, reload: () => void, bindings: Binding[] = []) {
  const [tick, refresh] = useState(0)
  const now = Date.now()
  let next = nextChange(limits ?? [], now, end ? Date.parse(end) : 0)
  for (const b of bindings) {
    if (b.revoked) continue
    if (b.startsAt > now) next = Math.min(next, b.startsAt)
    if (b.endsAt > now) next = Math.min(next, b.endsAt)
  }
  useEffect(() => {
    if (!Number.isFinite(next)) return
    const timer = window.setTimeout(() => {
      refresh(n => n + 1)
      // Recheck the server's current permission versions and delegation eligibility.
      if (Date.now() >= next) reload()
    }, Math.max(1, Math.min(next - Date.now(), 2_147_483_647)))
    return () => window.clearTimeout(timer)
  }, [next, reload, tick])
  return now
}
