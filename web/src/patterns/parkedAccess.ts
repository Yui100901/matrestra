import type { Client } from '../api/client'
import type { Account } from '../api/generated'

// The originating editor may be unmounted when a grant changes. Only the
// forms with parked data subscribe, and only for their current session.
type Check = (me: Account) => void
const checks = new WeakMap<Client, Set<Check>>()

export function watchAccess(client: Client, check: Check) {
  const active = checks.get(client) ?? new Set<Check>()
  active.add(check)
  checks.set(client, active)
  return () => active.delete(check)
}

export function recheckParked(client: Client, me: Account) {
  checks.get(client)?.forEach(check => check(me))
}
