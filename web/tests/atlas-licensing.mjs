// Run via tools/atlas-licensing.sh. Real product handlers, simulated
// installations and question banks. Requests use the unwrapped HTTP API.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { pathToFileURL } from 'node:url'
import { request } from 'playwright-core'
import { attachLicensing, features } from '../../integrations/noetic-atlas/licensing.mjs'
import { openTerminal } from '../../integrations/noetic-atlas/terminal.mjs'
import { center } from './center-fixture.mjs'
import { records } from './center-check.mjs'
import { licenseBinary } from './client-process.mjs'
import { licenseCommand, product } from './commerce.mjs'
import { secret } from './live.mjs'
import { withHost } from './runtime.mjs'

const root = process.env.MATRESTRA_TEST_ATLAS
assert.ok(root && !process.env.SEED_PATH && !process.env.DATABASE_PATH && !process.env.MATRESTRA_BIN)
const load = path => import(pathToFileURL(join(root, 'dist/server', path)))
const { buildApp } = await load('index.js')
const { questionSchema } = await load('core/validation.js')
const prefix = '/api/content-quality/'
const log = (step, fields) => console.log(JSON.stringify({ step, ...fields }))

async function installation(runtime, fixture, name, clients) {
  let db
  const app = await buildApp({
    databasePath: ':memory:', staticRoot: join(runtime.root, 'empty'), dailyPushScheduler: false,
    onStore(store) {
      db = store.database
      const now = new Date().toISOString()
      store.put('domains', 'demo', { id: 'demo', name: '模拟题库', description: '', sortOrder: 0 })
      store.put('categories', 'cat', { id: 'cat', name: '基础', domainId: 'demo', description: '', parentId: null, sortOrder: 0 })
      for (const id of ['Q1', 'Q2']) {
        const q = questionSchema.parse({ id, title: '模拟题 ' + id, type: 'single_choice', stemMarkdown: id + ' 每分钟有多少秒？',
          options: [{ key: 'A', text: '60' }, { key: 'B', text: '60' }], correctAnswers: ['A'], answerMarkdown: 'A',
          explanationMarkdown: '每分钟 60 秒。', categoryIds: ['cat'], status: 'published', createdAt: now, updatedAt: now })
        store.put('questions', q.id, q)
      }
    },
  })
  const terminal = await openTerminal({ binary: licenseBinary(runtime.root), ca: join(runtime.root, 'server.pem'), origin: runtime.origin })
  const gate = attachLicensing(app, terminal)
  const client = { app, gate, name, read: id => db.getRecord('quality_scans', id) }
  clients.push(client)
  const target = await fixture.install(terminal.publicKey, '模拟安装 ' + name)
  client.id = target.software.installationId
  assert.equal(await gate.enroll(target.enrollment), 'ok')
  assert.equal(await gate.connect(), 'ok')
  const address = await app.listen({ host: '127.0.0.1', port: 0 })
  client.hit = async (method, path, expected, body = {}) => {
    const res = await fetch(address + prefix + path, {
      method, headers: { 'Content-Type': 'application/json', 'X-Feature': 'quality.overview', 'X-License-Allowed': 'true' },
      body: method === 'POST' ? JSON.stringify(body) : undefined, signal: AbortSignal.timeout(20000),
    })
    assert.equal(res.status, expected, name + ' ' + method + ' ' + path + ' returned ' + res.status)
    if (method === 'HEAD') return
    const data = await res.json()
    if (expected >= 400) {
      assert.equal(data.error.code, expected === 403 ? 'LICENSE_DENIED' : 'LICENSE_UNAVAILABLE')
      assert.deepEqual(Object.keys(data.error).sort(), ['code', 'message'])
    }
    return data
  }
  return client
}

async function scenario(fixture, runtime, clients) {
  const { save, productId } = fixture
  const install = name => installation(runtime, fixture, name, clients)
  const a = await install('A'), b = await install('B'), c = await install('C')
  const other = await product(save, '模拟对照产品', features)
  const foreign = await save('licenses', { action: 'issue', productId: other.id, requestId: secret(), count: 1,
    terms: { durationSeconds: 3600, bindingLimit: 3, seatLimit: 2, entitlements: ['pro'] } })
  assert.equal(await c.gate.activate(foreign.keys[0].key, secret()), 'business_denied')
  await c.hit('GET', 'overview', 200)
  await c.hit('HEAD', 'overview', 200)
  await c.hit('POST', 'scans', 403)

  const now = Date.now()
  const cutover = { reference: 'LC-0000000000000001', previousState: 'active', expiresAt: now + 3600000,
    stoppedAt: now - 3000, offlineUntil: now - 10, registrationDenied: true, heartbeatDenied: true, renewalDenied: true }
  const issuance = await save('licenses', { action: 'issue', requestId: secret(), productId, count: 1, cutover,
    terms: { durationSeconds: 0, bindingLimit: 3, seatLimit: 2, entitlements: ['pro'] } })
  const [key] = issuance.keys
  const detail = () => fixture.detail(key.id)
  const change = async (action, patch) => save('licenses', licenseCommand((await detail()).license, action, patch))
  async function seats(...holders) {
    const view = await detail()
    assert.equal(view.occupied, holders.length)
    assert.ok(holders.length <= 2 && view.bindings.length <= 3 && !view.graceEnabled)
    const expected = holders.map(x => x.id).sort()
    assert.deepEqual(view.bindings.filter(x => x.seatUntil > view.asOf).map(x => x.installationId).sort(), expected)
    records(runtime.root, db => {
      const ids = db.prepare('SELECT installation_id FROM license_leases WHERE license_id=? AND refreshed_at<=? AND expires_at>?')
        .all(key.id, view.asOf, view.asOf).map(x => x.installation_id).sort()
      assert.deepEqual(ids, expected)
    })
    return view
  }
  const issued = await seats()
  assert.deepEqual(issued.cutover, cutover)
  const early = cutover.expiresAt - issued.license.expiresAt
  assert.ok(early >= 0 && early < 1000 && issued.license.issuedAt === issued.license.activatedAt)
  for (const x of clients) assert.equal(await x.gate.activate(key.key, secret()), 'ok')
  const bound = await seats()
  assert.equal(bound.license.expiresAt, issued.license.expiresAt)
  assert.equal(bound.bindings.length, 3)
  assert.equal(await a.gate.acquire(), 'ok')
  assert.equal(await b.gate.acquire(), 'ok')
  assert.equal(await c.gate.acquire(), 'seat_quota')
  const first = await seats(a, b)
  const routes = ['GET scans', 'POST scans', 'GET scans/sample', 'POST scans/sample/process', 'POST scans/sample/cancel',
    'GET issues', 'GET questions', 'GET issues/sample', 'POST issues/sample/review-context', 'POST review-contexts',
    'POST issues/sample/resolve', 'POST issues/resolve']
  await Promise.all(routes.map(route => {
    const [method, path] = route.split(' ')
    return c.hit(method, path + '?feature=quality.overview', 403, { feature: 'quality.overview' })
  }))
  await c.hit('HEAD', 'scans', 403)
  const overview = await c.hit('GET', 'overview', 200)
  assert.equal(overview.latestScan, null)
  let dispatched = 0
  await assert.rejects(c.gate.runScan(() => ++dispatched), { code: 'LICENSE_DENIED' })
  assert.equal(dispatched, 0)
  const run = await a.hit('POST', 'scans', 201)
  const process = 'scans/' + run.id + '/process'
  assert.equal((await a.hit('POST', process, 200, { batchSize: 1 })).processed, 1)
  log('raw HTTP + background', { free: 1, protected: routes.length, thirdDenied: true, unauthorizedWrites: 0, earlyByMs: early })

  await runtime.restart(async () => {
    await a.hit('POST', process, 503, { batchSize: 1 })
    await a.hit('GET', 'overview', 503)
    assert.equal(a.read(run.id).processed, 1)
  })
  assert.equal(await a.gate.renew(), 'ok')
  const done = await a.hit('POST', process, 200, { batchSize: 1 })
  assert.equal(done.status, 'completed')
  assert.equal(done.ruleCounts.duplicate_options, 2)
  assert.equal(await b.gate.runScan(() => ++dispatched), 1)
  const original = first.bindings.find(v => v.installationId === b.id)
  // No injected clock. B renews without a manual heartbeat or another request.
  await delay(Math.max(0, original.lastHeartbeat + 60050 - Date.now()))
  let tick
  for (let i = 0; i < 80; i++) {
    tick = (await seats(a, b)).bindings.find(v => v.installationId === b.id)
    if (tick.lastHeartbeat > original.lastHeartbeat) break
    await delay(100)
  }
  assert.equal(tick.seatSince, original.seatSince)
  assert.ok(tick.lastHeartbeat - original.lastHeartbeat >= 59000 && tick.seatUntil > original.seatUntil)
  log('automatic heartbeat after restart', { elapsedMs: tick.lastHeartbeat - original.lastHeartbeat, occupied: 2 })
  assert.equal(await a.gate.disconnect(), 'ok')
  await seats(b)
  assert.equal(await c.gate.acquire(), 'ok')
  await seats(b, c)
  const pending = await c.hit('POST', 'scans', 201)
  const nextBatch = 'scans/' + pending.id + '/process'
  await c.hit('POST', nextBatch, 200, { batchSize: 1 })
  const before = c.read(pending.id)
  assert.equal(before.processed, 1)
  await change('revoke')
  await c.hit('POST', nextBatch, 403, { batchSize: 1 })
  await c.hit('POST', 'scans/' + pending.id + '/cancel', 403)
  await b.hit('GET', 'issues', 403)
  await assert.rejects(b.gate.runScan(() => ++dispatched), { code: 'LICENSE_DENIED' })
  assert.equal(dispatched, 1)
  assert.deepEqual(c.read(pending.id), before)
  await c.hit('GET', 'overview', 200)
  const final = await seats()
  assert.equal(final.bindings.length, 0)
  records(runtime.root, db => {
    const audit = JSON.stringify(db.prepare('SELECT * FROM audit_records').all())
    assert.ok(!audit.includes(key.key) && !audit.includes(foreign.keys[0].key))
  })
  log('revocation during scan', { before: before.processed, after: c.read(pending.id).processed, seats: final.occupied, bindings: final.bindings.length })
}

const owner = { request: await request.newContext() }
const editor = { request: await request.newContext() }
try {
  await withHost('', async (url, code, runtime) => {
    const fixture = await center(owner, editor, url, code, { name: '认知星图 · 服务端模拟', version: '1.2', features })
    execFileSync('go', ['build', '-trimpath', '-o', licenseBinary(runtime.root), './examples/license-client'], {
      cwd: '..', env: { ...process.env, CGO_ENABLED: '0' },
    })
    const clients = []
    try { await scenario(fixture, runtime, clients) }
    finally { await Promise.all(clients.map(c => c.app.close())) }
  }, run => run('setup-code'), 'license', { devices: true })
  log('passed', { simulated: true, realCustomers: 0 })
} finally {
  await owner.request.dispose()
  await editor.request.dispose()
}
