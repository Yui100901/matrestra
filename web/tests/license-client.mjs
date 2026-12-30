import assert from 'node:assert/strict'
import { existsSync } from 'node:fs'
import { request } from 'playwright-core'
import { withHost } from './runtime.mjs'
import { secret } from './live.mjs'
import { center } from './center-fixture.mjs'
import { edit, register, withTerminals } from './client-process.mjs'

const owner = { request: await request.newContext() }
const editor = { request: await request.newContext() }
let temporary
try {
  await withHost('', async (url, code, runtime) => {
    temporary = runtime.root
    const fixture = await center(owner, editor, url, code)
    const { product } = await fixture.read()
    await fixture.change('policy', { features: product.features, grace: true })
    const issued = await fixture.issue(3600)
    await withTerminals(runtime, async start => {
      const { call } = await register(start, fixture, 'Go 接入示例', true)
      const claim = { key: issued.key, requestId: secret() }
      await call('authorizeFree', { feature: edit }, 'business_denied')
      await call('subscription', {}, 'business_denied')
      const active = await call('activate', { key: issued.key })
      await call('subscription', { key: issued.key }, 'invalid_message')
      const view = (await call('subscription')).subscription
      assert.deepEqual(Object.keys(view).sort(), ['installationId', 'releaseId', 'bindingId', 'bindingGeneration',
        'state', 'asOf', 'activatedAt', 'expiresAt', 'bindingLimit', 'seatLimit', 'seatUntil', 'entitlements'].sort())
      assert.equal(view.bindingId, active.bindingId)
      assert.equal(view.state, 'active')
      assert.equal(view.expiresAt, active.licenseUntil)
      assert.equal(view.expiresAt - view.activatedAt, 3600000)
      assert.deepEqual(view.entitlements, ['pro'])
      assert.deepEqual([view.bindingLimit, view.seatLimit, view.seatUntil], [3, 2, 0])
      assert.equal((await fixture.detail(issued.id)).occupied, 0)
      const first = await call('heartbeat')
      assert.equal((await call('subscription')).subscription.seatUntil, first.seatUntil)
      assert.equal(first.bindingId, active.bindingId)
      assert.equal(first.seatUntil - first.refreshedAt, 120000)
      assert.equal(first.graceUntil, first.seatUntil)
      assert.equal(first.licenseUntil, active.licenseUntil)
      await call('authorize', { feature: edit })
      const local = async expected => assert.equal((await call('offline', { feature: edit })).allowed, expected)
      await local(false)
      await runtime.restart(async () => {
        await call('heartbeat', {}, 'unreachable')
        await local(true)
        await call('authorize', { feature: edit }, 'unreachable')
        assert.equal((await call('offline', { feature: { key: 'control', capability: 1 } })).allowed, false)
      })
      await call('renew')
      await local(false)
      const persisted = await fixture.detail(issued.id)
      assert.equal(persisted.occupied, 1)
      assert.equal(persisted.bindings[0].seatUntil, first.seatUntil)
      assert.equal(persisted.license.expiresAt, active.licenseUntil)
      assert.equal((await call('heartbeat')).startedAt, first.startedAt)
      await call('disconnect')
      await call('heartbeat', {}, 'session_required')
      assert.equal((await fixture.detail(issued.id)).occupied, 0)
      await call('connect')
      const recovered = (await call('subscription')).subscription
      assert.equal(recovered.bindingId, active.bindingId)
      assert.equal(recovered.seatUntil, 0)
      assert.equal((await call('activate', claim)).bindingId, active.bindingId)
      assert.equal((await call('activate', claim)).licenseUntil, active.licenseUntil)
      assert.equal((await call('heartbeat')).licenseUntil, active.licenseUntil)
      await call('disconnect')
    })
    console.log('Go example passed registration, activation, real outage, restart, session renewal and reauthentication')
  }, run => run('setup-code'), 'license', { devices: true })
  assert.ok(temporary && !existsSync(temporary), 'example did not clean up')
} finally {
  await owner.request.dispose()
  await editor.request.dispose()
}
