// Run via tools/pilot-license.sh. Keep raw keys, registration material, session
// handles, database contents and learning data out of the acceptance record.
import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'
import { request } from 'playwright-core'
import { center } from './center-fixture.mjs'
import { records } from './center-check.mjs'
import { licenseCommand, product } from './commerce.mjs'
import { register, withTerminals } from './client-process.mjs'
import { secret } from './live.mjs'
import { withHost } from './runtime.mjs'
import { atlas, features } from './pilot-atlas.mjs'

const root = process.env.MATRESTRA_TEST_ATLAS
assert.ok(root && !process.env.SEED_PATH && !process.env.MATRESTRA_BIN, 'use the isolated pilot launcher')
const event = (step, fields) => console.log(JSON.stringify({ step, ...fields }))
const paid = { key: 'quality.scan', capability: 1 }

async function scenario(fixture, runtime, start, clients) {
  const { save, productId } = fixture
  const key = await fixture.issue(3600, 3, 2)
  const detail = () => fixture.detail(key.id)
  const change = async (action, values) => save('licenses', licenseCommand((await detail()).license, action, values))
  async function install(label) {
    const target = await register(start, fixture, '模拟安装 ' + label)
    const app = await atlas(root, target.call)
    const client = { ...target, label, app }
    clients.push(client)
    return client
  }
  async function activate(c) {
    c.binding = await c.call('activate', { key: key.key, requestId: secret() })
  }
  async function heartbeat(c, expected = 'ok') {
    const lease = await c.call('heartbeat', {}, expected)
    if (lease.code === 'ok') {
      assert.equal(lease.bindingId, c.binding.bindingId)
      assert.equal(lease.graceUntil ?? 0, 0)
      assert.equal(lease.seatUntil, Math.min(lease.refreshedAt + 120000, lease.licenseUntil))
      c.lease = lease
    }
    return lease
  }
  async function sample(step, holders) {
    const { asOf, occupied, bindings, graceEnabled, license } = await detail()
    assert.equal(graceEnabled, false)
    assert.equal(license.terms.bindingLimit, 3)
    assert.equal(license.terms.seatLimit, 2)
    assert.ok(occupied <= 2 && bindings.length <= 3 && bindings.every(b => !b.graceUntil))
    const seats = bindings.filter(b => b.seatUntil > asOf)
    const expected = holders.map(c => c.id).sort()
    assert.equal(occupied, seats.length)
    assert.deepEqual(seats.map(b => b.installationId).sort(), expected)
    // Compare the durable ledger at the same instant, not the online count.
    records(runtime.root, db => {
      const rows = db.prepare('SELECT installation_id FROM license_leases WHERE license_id=? AND refreshed_at<=? AND expires_at>?')
        .all(key.id, asOf, asOf)
      assert.deepEqual(rows.map(r => r.installation_id).sort(), expected)
    })
    const terms = bindings.map(b => {
      const c = clients.find(x => x.id === b.installationId)
      if (b.seatUntil > asOf) assert.equal(b.seatUntil, c.lease.seatUntil)
      return { client: c.label, online: b.online, last: b.lastHeartbeat, until: b.seatUntil }
    })
    event(step, { asOf, occupied, state: license.state, terms })
    return { asOf, bindings, license }
  }
  async function denied(c, code = 'business_denied', pending) {
    const before = c.app.dispatched()
    const result = pending ? await c.app.process(pending) : await c.app.start()
    assert.equal(result.code, code)
    assert.equal(c.app.dispatched(), before)
    event('scan denied', { client: c.label, code, pending: !!pending })
  }
  async function scan(c) {
    const run = await c.app.start()
    assert.equal(run.code, 'ok')
    assert.equal(run.data.status, 'ready')
    const result = await c.app.process(run.data.id)
    assert.equal(result.code, 'ok')
    assert.equal(result.data.status, 'completed')
    assert.equal(result.data.processed, 1)
    assert.equal(result.data.ruleCounts.duplicate_options, 1)
    event('scan completed', { client: c.label, processed: result.data.processed, findings: result.data.findings })
  }
  const a = await install('A'), b = await install('B'), c = await install('C')
  const wrong = await product(save, '对照产品', features)
  const other = await save('licenses', { action: 'issue', productId: wrong.id, requestId: secret(), count: 1,
    terms: { durationSeconds: 3600, bindingLimit: 3, seatLimit: 2, entitlements: ['pro'] } })
  await c.call('activate', { key: other.keys[0].key, requestId: secret() }, 'business_denied')
  assert.equal((await fixture.read()).product.id, productId)
  assert.equal((await c.app.overview()).code, 'ok')
  await c.call('authorizeFree', { feature: paid }, 'business_denied')
  for (const x of clients) await activate(x)
  const zero = await sample('activation only', [])
  assert.equal(zero.bindings.length, 3)
  assert.ok(zero.bindings.every(x => x.online))
  await heartbeat(a)
  const firstB = await heartbeat(b)
  await heartbeat(c, 'seat_quota')
  await denied(c)
  assert.equal((await c.app.overview()).code, 'ok')
  await scan(a)
  await scan(b)
  const pending = (await a.app.start()).data.id
  const full = await sample('C online but no seat', [a, b])
  assert.ok(full.bindings.find(x => x.installationId === c.id).online)

  // No clock injection. A stops commercial heartbeats. B alone renews after
  // 60 seconds, then again on the next tick. No client receives offline grace.
  for (let i = 1; i <= 2; i++) {
    await delay(Math.max(0, firstB.refreshedAt + i * 60000 - Date.now()))
    const refresh = await heartbeat(b)
    assert.equal(refresh.startedAt, firstB.startedAt)
    assert.ok(refresh.refreshedAt >= firstB.refreshedAt + i * 60000 - 1000)
    if (i === 1) await sample('B 60s renewal', [a, b])
  }
  await delay(Math.max(0, a.lease.seatUntil + 5 - Date.now()))
  const expired = await sample('A expired before C heartbeat', [b])
  assert.ok(expired.asOf >= a.lease.seatUntil)
  await denied(a, 'business_denied', pending)
  await denied(c)
  await heartbeat(c)
  await scan(c)
  await sample('C admitted', [b, c])
  await runtime.restart(async () => {
    await heartbeat(c, 'unreachable')
    await denied(c, 'unreachable')
    assert.equal((await c.call('offline', { feature: paid })).allowed, false)
  })
  await c.call('renew')
  await scan(c)
  await sample('restart', [b, c])
  await change('shorten', { seconds: (await detail()).license.terms.durationSeconds })
  assert.equal((await sample('commercial expiry', [])).license.state, 'expired')
  await denied(c)
  await change('renew', { seconds: 3600 })
  await denied(c)
  await sample('renewal without a seat', [])
  // Real simultaneous requests. Exactly two winners, checked independently.
  const codes = await Promise.all(clients.map(x => heartbeat(x, null).then(r => r.code)))
  assert.deepEqual(codes.toSorted(), ['ok', 'ok', 'seat_quota'])
  const [winner, kept] = clients.filter((_, i) => codes[i] === 'ok')
  const loser = clients[codes.indexOf('seat_quota')]
  event('three simultaneous heartbeats', { codes })
  await sample('race', [winner, kept])
  await Promise.all([scan(winner), scan(kept)])
  await denied(loser)
  const replacement = await install('D')
  await replacement.call('activate', { key: key.key, requestId: secret() }, 'binding_quota')
  await change('transfer', { bindingId: winner.binding.bindingId, destination: replacement.id })
  await denied(winner)
  await winner.call('activate', { key: key.key, requestId: secret() }, 'business_denied')
  await sample('transfer', [kept])
  await activate(replacement)
  await heartbeat(replacement)
  await scan(replacement)
  await sample('replacement', [kept, replacement])
  await change('revoke')
  for (const x of clients) await denied(x)
  assert.equal((await replacement.app.overview()).code, 'ok')
  const revoked = await sample('revoked', [])
  assert.equal(revoked.license.state, 'revoked')
  assert.equal(revoked.bindings.length, 0)
  const trial = await transition(fixture, a, scan)
  records(runtime.root, db => {
    const audit = JSON.stringify(db.prepare('SELECT * FROM audit_records').all())
    for (const v of [key.key, other.keys[0].key, trial.key, ...clients.map(x => x.target.enrollment.code)]) {
      assert.ok(!audit.includes(v), 'unredacted audit')
    }
  })
}

// Rehearse the seven fictional rows in docs/pilot-license.md. The old
// service is not contacted. Require both stop and offline-expiry evidence
// before carrying any existing time into the new license.
function rehearsal() {
  const at = Date.UTC(2026, 11, 26)
  const hour = 3600_000
  const first = at + hour, second = at + 24 * hour
  const rows = [
    // id, previous state, expiry, cutover window
    ['S01', 'active', at + 2 * hour, first],
    ['S02', 'active', at + 7 * 24 * hour, second],
    ['S03', 'active', at + 600_000, first],
    ['S04', 'active', at - hour, first],
    ['S05', 'unactivated', null, first],
    ['S06', 'revoked', at + 7 * 24 * hour, first],
    ['S07', 'active', null, first],
  ]
  function remaining(state, until, now) {
    if (state === 'revoked') return 0
    if (state !== 'active' || !Number.isSafeInteger(until)) return null
    return Math.max(0, Math.floor((until - now) / 1000))
  }
  function eligible([, state, until, window], stopped, offlineUntil) {
    if (stopped !== true || !Number.isSafeInteger(offlineUntil) || offlineUntil > window) return 0
    return remaining(state, until, window) ?? 0
  }
  const inventory = rows.map(([, state, until]) => remaining(state, until, at))
  const transfer = rows.map(row => eligible(row, true, row[3]))
  assert.deepEqual(inventory, [7200, 604800, 600, 0, null, 0, null])
  assert.deepEqual(transfer, [3600, 518400, 0, 0, 0, 0, 0])
  for (const row of rows) {
    assert.equal(eligible(row, false, row[3]), 0)
    assert.equal(eligible(row, true, null), 0)
    assert.equal(eligible(row, true, row[3] + 1), 0)
  }
  event('mock old terms', { ids: rows.map(row => row[0]), inventory, transfer })
  return transfer[0]
}

async function transition(fixture, client, scan) {
  const remaining = rehearsal()
  const oldUntil = Date.now() + remaining * 1000
  const trial = await fixture.issue(remaining)
  const detail = () => fixture.detail(trial.id)
  const initial = await detail()
  assert.equal(initial.license.activatedAt, 0)
  assert.equal(initial.occupied, 0)
  // Delay delivery. Duration begins only on first activation, so trim the
  // overshoot with the operator before admitting the first business request.
  await delay(1100)
  await client.call('activate', { key: trial.key, requestId: secret() })
  const first = await detail()
  const excess = Math.ceil((first.license.expiresAt - oldUntil) / 1000)
  assert.ok(excess >= 1 && first.occupied === 0)
  await fixture.save('licenses', licenseCommand(first.license, 'shorten', { seconds: excess }))
  const corrected = await detail()
  assert.ok(corrected.occupied === 0 && corrected.license.expiresAt <= oldUntil)
  assert.ok(oldUntil - corrected.license.expiresAt < 1000)
  await client.call('heartbeat')
  await scan(client)
  const current = await detail()
  assert.equal(current.occupied, 1)
  await fixture.save('licenses', licenseCommand(current.license, 'revoke'))
  const stopped = await detail()
  assert.equal(stopped.occupied, 0)
  assert.equal(stopped.bindings.length, 0)
  assert.equal((await client.app.start()).code, 'business_denied')
  event('mock legacy cutover', { remaining, trimSeconds: excess,
    earlyByMs: oldUntil - corrected.license.expiresAt, afterStop: stopped.occupied })
  return trial
}

const owner = { request: await request.newContext() }
const editor = { request: await request.newContext() }
try {
  await withHost('', async (url, code, runtime) => {
    const fixture = await center(owner, editor, url, code, { name: '认知星图 · 模拟试点', version: '1.2', features })
    await withTerminals(runtime, async start => {
      const clients = []
      try { await scenario(fixture, runtime, start, clients) }
      finally { await Promise.all(clients.map(c => c.app.close())) }
    })
  }, run => run('setup-code'), 'license', { devices: true })
  event('passed', { simulated: true, realCustomers: 0 })
} finally {
  await owner.request.dispose()
  await editor.request.dispose()
}
