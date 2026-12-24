import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { api, assign, member, secret } from './live.mjs'
import { center, centerModules } from './center-fixture.mjs'
import { grantRenewal, licenseCommand, product } from './commerce.mjs'
import { edit, register, withTerminals } from './client-process.mjs'
import { buildRecord, observer, records, renewAtZoom } from './center-check.mjs'

async function scenario(ctx, start) {
  const { tag, url, runtime, fixture, key, editor, auditor } = ctx
  buildRecord(ctx)
  const check = observer(ctx)
  const current = async () => (await fixture.detail(key.id)).license
  const change = async (action, values) => fixture.save('licenses', licenseCommand(await current(), action, values))
  const limits = seatLimit => change('limits', { limits: { bindingLimit: 3, seatLimit } })
  const pulse = async (x, expected = 'ok') => {
    const result = await x.call('heartbeat', {}, expected)
    if (result.code === 'ok') x.lease = result
    return result.code
  }
  const activate = async x => {
    const claim = { requestId: secret(), key: key.key }
    x.binding = await x.call('activate', claim)
    return x.binding
  }
  const testFeature = (x, expected = 'ok') => x.call('authorize', { feature: edit }, expected)
  const terminals = []
  for (const name of ['东站', '南站', '西站']) terminals.push(await register(start, fixture, name, true))
  const active = await Promise.all(terminals.map(activate))
  assert.equal(new Set(active.map(x => x.bindingId)).size, 3)
  assert.equal(new Set(active.map(x => x.licenseUntil)).size, 1)
  const first = await Promise.all(terminals.map(x => pulse(x, null)))
  assert.deepEqual(first.toSorted(), ['ok', 'ok', 'seat_quota'])
  const [a, b] = terminals.filter((_, i) => first[i] === 'ok')
  const c = terminals[first.indexOf('seat_quota')]
  const heart = 'identity.device.heartbeat'
  await testFeature(a)
  await testFeature(b)
  await testFeature(c, 'business_denied')
  await check('three competing for two', [a, b], heart, c.target.node.id, 'denied')

  // Fully stop and reopen the same database. Navigating away closes UI event
  // streams without signing out the operator or changing device sessions.
  await Promise.all([editor.goto('about:blank'), auditor.goto('about:blank')])
  await runtime.restart(async () => {
    await pulse(a, 'unreachable')
    assert.equal((await a.call('offline', { feature: edit })).allowed, true)
    await testFeature(a, 'unreachable')
  })
  await a.call('renew')
  assert.equal((await a.call('offline', { feature: edit })).allowed, false)
  await testFeature(a)
  assert.equal((await current()).expiresAt, a.binding.licenseUntil)
  await check('restart and renewal of device session', [a, b], 'identity.device.renew', a.target.node.id)

  await fixture.manage(b.target, 'offline')
  await pulse(b, 'authentication_denied')
  await pulse(b, 'session_required')
  await check('forced sign-out', [a], 'identity.offline', b.target.device.id)
  await b.call('connect')
  await testFeature(b, 'business_denied')
  await pulse(b)
  await check('fresh proof and heartbeat', [a, b], heart, b.target.node.id)

  await limits(3)
  await pulse(c)
  const since = a.lease.startedAt
  await pulse(a)
  assert.equal(a.lease.startedAt, since)
  assert.ok(a.lease.refreshedAt >= c.lease.refreshedAt)
  await check('three seats and continuous refresh', [a, b, c], heart, a.target.node.id)
  await limits(2)
  await testFeature(c, 'business_denied')
  await pulse(c, 'seat_quota')
  await check('three down to two', [a, b], 'licenses.limits')

  // Reach the actual commercial deadline immediately without changing a clock.
  await change('shorten', { seconds: (await current()).terms.durationSeconds })
  await pulse(a, 'business_denied')
  await testFeature(b, 'business_denied')
  assert.equal((await current()).state, 'expired')
  await check('commercial deadline', [], 'licenses.shorten')
  await renewAtZoom(ctx)
  await testFeature(a, 'business_denied')
  const renewed = await check('renewal and exact replay', [], 'licenses.renew')
  assert.equal(renewed.events.filter(e => e.action === 'licenses.renew').length, 1)
  records(runtime.root, db => {
    assert.equal(db.prepare("SELECT count(*) n FROM audit_records WHERE target=? AND action='licenses.renew' AND outcome='ok'").get(key.id).n, 1)
    assert.equal(db.prepare("SELECT count(*) n FROM license_events WHERE license_id=? AND action='licenses.renew'").get(key.id).n, 1)
  })
  await pulse(a)
  assert.ok(a.lease.startedAt > since && a.lease.licenseUntil === renewed.license.expiresAt)
  await check('first heartbeat after renewal', [a], heart, a.target.node.id)

  const other = await register(start, fixture, '替换终端')
  await change('transfer', { bindingId: a.binding.bindingId, destination: other.id })
  await pulse(a, 'business_denied')
  await a.call('activate', { key: key.key, requestId: secret() }, 'business_denied')
  await check('transfer removes old seat', [], 'licenses.transfer')
  await activate(other)
  await pulse(other)
  await testFeature(other)
  await check('new installation', [other], heart, other.target.node.id)
  await fixture.manage(other.target, 'ban')
  await pulse(other, 'authentication_denied')
  await other.call('connect', {}, 'authentication_denied')
  await check('ban and failed reconnect', [], 'identity.ban', other.target.device.id)

  await pulse(b)
  await change('revoke')
  await testFeature(b, 'business_denied')
  await pulse(b, 'business_denied')
  const revoked = await check('revocation', [], 'licenses.revoke')
  assert.equal(revoked.bindings.length, 0)
  assert.equal(revoked.license.state, 'revoked')
  records(runtime.root, db => {
    const audit = JSON.stringify(db.prepare('SELECT * FROM audit_records').all())
    for (const value of [key.key, ...[...terminals, other].map(x => x.target.enrollment.code)]) {
      assert.ok(!audit.includes(value), 'credential found in audit')
    }
  })
  console.log(tag, 'L1, L2 and U2 passed')
}

async function run(tag) {
  const browser = await launch()
  let root
  const errors = []
  try {
    await withHost('dist-' + tag, async (url, code, runtime) => {
      root = runtime.root
      const page = async width => {
        const p = await browser.newPage({ viewport: { width, height: 880 } })
        p.setDefaultTimeout(25000)
        p.on('pageerror', e => errors.push(e.name))
        return p
      }
      const admin = await page(1200)
      const editor = await page(320)
      const auditor = await page(800)
      const fixture = await center(admin, editor, url, code)
      const list = await api(admin, url, 'modules')
      // Match the linked package, then check the enabled subset independently.
      // tools/packages.py separately pins the full installation inventory.
      const expected = tag === 'license'
        ? ['platform', 'iam', ...centerModules]
        : JSON.parse(readFileSync(new URL('../assemblies/complete.json', import.meta.url), 'utf8')).map(m => m.id)
      assert.deepEqual(list.map(m => m.id).sort(), expected.sort())
      assert.ok(list.every(m => (m.state === 'enabled') === (['platform', 'iam', ...centerModules].includes(m.id))))
      const { product: p } = await fixture.read()
      await fixture.change('policy', { grace: true, features: p.features })
      const hidden = await product(fixture.save, '隔离产品')
      const viewer = await member(admin, auditor, url, 'auditor', '验收审计员')
      await assign(admin, url, viewer.id, '只读审计', ['platform.audit'])
      const initial = await page(1200)
      const user = await member(admin, initial, url, 'renewal', '限定产品许可运营员')
      await initial.close()
      await grantRenewal(admin, url, user, fixture.productId)
      const key = await fixture.issue(3600)
      const context = { tag, url, runtime, fixture, key, editor, auditor, hidden, user }
      console.log(tag, 'fresh database, 8 enabled modules, installed', list.length)
      await withTerminals(runtime, start => scenario(context, start))
      assert.deepEqual(errors, [])
    }, run => run('setup-code'), tag, { devices: true })
    assert.ok(root && !existsSync(root), 'temporary instance still present')
    console.log(tag, 'temporary database, keys and processes cleaned up')
  } finally {
    await browser.close()
  }
}

const selected = process.argv.slice(2)
for (const tag of selected.length ? selected : ['license', 'complete']) {
  assert.ok(['license', 'complete'].includes(tag))
  await run(tag)
}
