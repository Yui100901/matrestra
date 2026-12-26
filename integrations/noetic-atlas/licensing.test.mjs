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
