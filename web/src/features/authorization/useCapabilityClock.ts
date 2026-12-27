import { useCallback, useEffect, useMemo, useRef } from 'react'
import type { Authorization, Capabilities } from '../../api/generated'
import { useGrantClock } from './useGrantClock'

// A space permission only exposes when it could disappear. An object also
// displays the individual sources, so invalidate on the first source expiry.
function validUntil(result?: Capabilities | Capabilities[]) {
  let next = Infinity
  for (const row of Array.isArray(result) ? result : result ? [result] : []) {
    if (row.spaceValidUntil) next = Math.min(next, row.spaceValidUntil)
    for (const object of row.objects) for (const source of object.sources) {
      if (source.endsAt) next = Math.min(next, source.endsAt)
    }
  }
  return next
}

export function useCapabilityClock(result?: Capabilities | Capabilities[], refresh?: () => void, history?: Authorization) {
  const end = useMemo(() => validUntil(result), [result])
  const checked = useRef(0)
  const reload = useCallback(() => {
    if (end <= Date.now()) checked.current = end
    refresh?.()
  }, [end, refresh])
  // Share one timer with any binding rows already shown on the member page.
  const now = useGrantClock(history, '', end, reload)
  const expired = end <= now
  useEffect(() => {
    // A late response can already be expired on first render. Hide it
    // immediately and retry at most once for the same deadline.
    if (expired && checked.current !== end) reload()
  }, [expired, end, reload])
  return { expired, now }
}
