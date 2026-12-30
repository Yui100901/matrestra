import assert from 'node:assert/strict'
import { test } from 'node:test'
import { attachLicensing } from './licensing.mjs'

function setup(call) {
  const hooks = {}
  const app = { hasRoute: () => true, addHook: (key, hook) => { hooks[key] = hook } }
  const gate = attachLicensing(app, { call, close: async () => {} })
  async function hit(url, method = 'GET') {
    const reply = { code(n) { this.status = n; return this }, send(value) { this.response = value } }
    await hooks.preHandler({ routeOptions: { url }, method }, reply)
    return reply
  }
  return { gate, hit, hooks }
}

test('router template controls free access, unknown quality routes require a fresh paid decision', async () => {
  const requests = []
  const { hit, gate } = setup(async (op, { feature } = {}) => {
    requests.push([op, feature?.key])
    return op === 'authorizeFree' ? { code: 'ok', idleUntil: Date.now() + 10000 } : { code: 'business_denied' }
  })
  assert.equal((await hit('/api/other')).status, undefined)
  assert.equal((await hit('/api/content-quality/overview', 'HEAD')).status, undefined)
  assert.equal((await hit('/api/content-quality/overview', 'POST')).status, 403)
  assert.equal((await hit('/api/content-quality/new/:id')).status, 403)
  assert.deepEqual(requests, [['authorizeFree', 'quality.overview'], ['authorize', 'quality.scan'], ['authorize', 'quality.scan']])
  await gate.close()
})

test('authorization is ordered, rejected on bad replies and unavailable during shutdown', async () => {
  let active = 0
  const replies = [{ code: 'ok', idleUntil: Date.now() + 10000 }, { code: 'business_denied' }, { code: 'ok' }, null]
  const { gate, hit, hooks } = setup(async () => {
    assert.equal(++active, 1)
    await Promise.resolve()
    active--
    if (replies.length === 0) throw Error('sensitive transport details')
    return replies.shift()
  })
  const runs = await Promise.all(Array.from({ length: 5 }, () => hit('/api/content-quality/scans')))
  assert.deepEqual(runs.map(r => r.status), [undefined, 403, 503, 503, 503])
  assert.ok(!JSON.stringify(runs).includes('sensitive'))
  await hooks.onClose()
  await assert.rejects(gate.runScan(() => assert.fail()), { statusCode: 503 })
})

test('a rejected renewal stops the 60 second timer until explicit acquisition', async t => {
  t.mock.timers.enable({ apis: ['setInterval'] })
  let heartbeats = 0
  const { gate } = setup(async op => {
    if (op === 'heartbeat') {
      if (++heartbeats === 2) return { code: 'seat_quota' }
      return { code: 'ok', seatUntil: Date.now() + 120000 }
    }
    return { code: 'ok' }
  })
  assert.equal(await gate.acquire(), 'ok')
  t.mock.timers.tick(59999)
  await gate.renew()
  assert.equal(heartbeats, 1)
  t.mock.timers.tick(1)
  await gate.renew()
  assert.equal(heartbeats, 2)
  t.mock.timers.tick(120000)
  await gate.renew()
  assert.equal(heartbeats, 2)
  await gate.acquire()
  await gate.disconnect()
  t.mock.timers.tick(60000)
  await gate.close()
  assert.equal(heartbeats, 3)
})

test('a new session cannot inherit the previous seat timer, including a queued tick', async t => {
  t.mock.timers.enable({ apis: ['setInterval'] })
  let seated = false, heartbeats = 0, batches = 0
  const { gate, hit } = setup(async op => {
    if (op === 'connect') seated = false
    if (op === 'heartbeat') {
      heartbeats++
      seated = true
      return { code: 'ok', seatUntil: Date.now() + 120000 }
    }
    if (op === 'authorize' && !seated) return { code: 'business_denied' }
    return { code: 'ok', idleUntil: Date.now() + 10000 }
  })
  t.after(() => gate.close())
  const processBatch = () => hit('/api/content-quality/scans/:id/process', 'POST')
  const batch = () => gate.runScan(() => ++batches)
  assert.equal(await gate.connect(), 'ok')
  assert.equal(await gate.acquire(), 'ok')
  assert.equal(await batch(), 1)

  // The timer fires while connect is already queued on the terminal.
  const reconnect = gate.connect()
  t.mock.timers.tick(60000)
  assert.equal(await reconnect, 'ok')
  assert.equal((await hit('/api/content-quality/overview')).status, undefined)
  assert.equal(heartbeats, 1)
  t.mock.timers.tick(120000)
  assert.equal((await processBatch()).status, 403)
  await assert.rejects(batch(), { code: 'LICENSE_DENIED' })
  assert.equal(batches, 1)
  assert.equal(heartbeats, 1)

  assert.equal(await gate.acquire(), 'ok')
  assert.equal(await gate.renew(), 'ok') // Same session, keep the new timer.
  t.mock.timers.tick(60000)
  assert.equal((await processBatch()).status, undefined)
  assert.equal(await batch(), 2)
  assert.equal(heartbeats, 3)
})

test('an interrupted reconnect leaves the old timer stopped', async t => {
  t.mock.timers.enable({ apis: ['setInterval'] })
  let heartbeats = 0, interrupted = false
  const { gate } = setup(async op => {
    if (op === 'connect' && interrupted) throw Error('connection lost')
    if (op === 'heartbeat') {
      heartbeats++
      return { code: 'ok', seatUntil: Date.now() + 120000 }
    }
    return { code: 'ok' }
  })
  t.after(() => gate.close())
  assert.equal(await gate.connect(), 'ok')
  assert.equal(await gate.acquire(), 'ok')
  interrupted = true
  assert.equal(await gate.connect(), 'unavailable')
  t.mock.timers.tick(60000)
  interrupted = false
  assert.equal(await gate.connect(), 'ok')
  assert.equal(heartbeats, 1)
})

function samplePlan(seatUntil = 0) {
  const asOf = Date.now()
  return { state: 'active', asOf, activatedAt: asOf - 60000, expiresAt: asOf + 3600000,
    bindingLimit: 3, seatLimit: 2, seatUntil, entitlements: ['pro'] }
}

test('a subscription is read without the Key, exposes only display fields and never grants access', async t => {
  const plan = samplePlan()
  const ops = []
  const { gate, hit } = setup(async (op, fields) => {
    ops.push([op, fields])
    if (op === 'subscription') return { code: 'ok', subscription: { ...plan, bindingId: 'internal', installationId: 'private', key: 'excluded' } }
    return { code: 'business_denied' }
  })
  t.after(() => gate.close())
  const view = await gate.subscription()
  assert.deepEqual(view, { code: 'ok', subscription: plan })
  assert.deepEqual(ops, [['subscription', undefined]])
  view.subscription.entitlements.pop()
  assert.deepEqual(plan.entitlements, ['pro'])
  assert.equal((await hit('/api/content-quality/scans', 'POST')).status, 403)
  assert.equal(ops[1][0], 'authorize')
})

test('expired subscriptions remain visible with zero limits and no seat', async t => {
  const plan = samplePlan()
  const subscription = { ...plan, state: 'expired', expiresAt: plan.asOf, seatLimit: 0, bindingLimit: 0 }
  const { gate } = setup(async op => op === 'subscription' ? { code: 'ok', subscription } : { code: 'ok' })
  t.after(() => gate.close())
  assert.deepEqual(await gate.subscription(), { code: 'ok', subscription })
})

test('a confirmed lost seat cancels queued renewal and requires explicit reacquisition', async t => {
  t.mock.timers.enable({ apis: ['setInterval'] })
  let heartbeats = 0
  let result = { code: 'unsupported_operation' }
  const { gate } = setup(async op => {
    if (op === 'subscription') return result
    if (op === 'heartbeat') {
      heartbeats++
      return { code: 'ok', seatUntil: Date.now() + 120000 }
    }
    return { code: 'ok' }
  })
  t.after(() => gate.close())
  assert.equal(await gate.acquire(), 'ok')
  assert.deepEqual(await gate.subscription(), result)
  t.mock.timers.tick(60000)
  result = { code: 'ok', subscription: samplePlan(Date.now() + 90000) }
  assert.deepEqual(await gate.subscription(), result)
  assert.equal(heartbeats, 2)
  result = { code: 'ok', subscription: samplePlan() }
  const query = gate.subscription()
  t.mock.timers.tick(60000)
  assert.deepEqual(await query, result)
  await gate.renew()
  assert.equal(heartbeats, 2)
  assert.equal(await gate.acquire(), 'ok')
  result = { code: 'business_denied', subscription: samplePlan() }
  assert.deepEqual(await gate.subscription(), { code: 'business_denied' })
  t.mock.timers.tick(60000)
  await gate.renew()
  assert.equal(heartbeats, 3)
})

test('a missing, malformed, late or failed query cannot expose a previous plan', async () => {
  const plan = samplePlan()
  const replies = [null, { code: 'ok' }, { code: 'ok', subscription: { ...plan, seatLimit: undefined } },
    { code: 'ok', subscription: { ...plan, seatUntil: plan.asOf + 120001 } },
    { code: 'ok', subscription: { ...plan, entitlements: Array.from({ length: 129 }, (_, i) => 'test.' + i) } },
    { code: 'ok', subscription: { ...plan, entitlements: ['pro', 'pro'] } },
    { code: 'ok', subscription: { ...plan, expiresAt: plan.asOf } }, { code: 'unexpected' }]
  let finish
  const { gate } = setup(async op => {
    if (op !== 'subscription') return { code: 'ok' }
    if (replies.length) return replies.shift()
    return new Promise(resolve => { finish = resolve })
  })
  for (let n = replies.length; n > 0; n--) assert.deepEqual(await gate.subscription(), { code: 'unavailable' })
  assert.equal(replies.length, 0)
  const query = gate.subscription()
  await Promise.resolve()
  const closed = gate.close()
  finish({ code: 'ok', subscription: plan })
  assert.deepEqual(await query, { code: 'unavailable' })
  await closed
  assert.deepEqual(await gate.subscription(), { code: 'unavailable' })
})
