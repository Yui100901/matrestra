import assert from 'node:assert/strict'
import test from 'node:test'
import { day, snapshot } from '../src/features/licenses/policy.ts'

const monthly = { action: 'renew', months: 1 }
const midnight = Date.parse('2027-04-01T00:00:00+08:00')

// Mar 31 → Apr 30 and Apr 1 → May 1 both add exactly 30 days.
function preview(asOf) {
  const current = { state: 'expired', revision: 2, terms: { durationSeconds: day } }
  const next = { state: 'active', revision: 3, terms: { durationSeconds: 31 * day },
    changedAt: asOf, expiresAt: asOf + 30 * day * 1000 }
  return { asOf, current, next, affected: [], occupied: [], displaced: [], overLimit: [] }
}

test('expired monthly renewal needs fresh consent when the UTC+8 anniversary changes', () => {
  const before = preview(midnight - 1), after = preview(midnight)
  assert.deepEqual(before.next.terms, after.next.terms)
  assert.notEqual(snapshot(before, monthly), snapshot(after, monthly))
})

test('a later sample on the same UTC+8 date keeps a monthly renewal valid across UTC midnight', () => {
  const later = midnight + 8 * 3600 * 1000
  assert.equal(snapshot(preview(later - 1), monthly), snapshot(preview(later), monthly))
})

test('a fixed renewal after expiry can cross UTC+8 midnight', () => {
  const fixed = { action: 'renew', seconds: 30 * day }
  assert.equal(snapshot(preview(midnight - 1), fixed), snapshot(preview(midnight), fixed))
})

test('an active monthly renewal keeps its existing anniversary across UTC+8 midnight', () => {
  const before = preview(midnight - 1)
  before.current = { ...before.current, state: 'active', expiresAt: midnight + 1000 }
  before.next.expiresAt = before.current.expiresAt + 30 * day * 1000
  const after = { ...before, asOf: midnight, next: { ...before.next, changedAt: midnight } }
  assert.equal(snapshot(before, monthly), snapshot(after, monthly))
})
