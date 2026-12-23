// Implementation-independent policy checks for the *local disposable* host.
// Only standard Node crypto/TLS and the documented v1 wire format are used
// on the device side. There is deliberately no external target argument.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { generateKeyPairSync, sign } from 'node:crypto'
import { request as post } from 'node:https'
import { join } from 'node:path'
import { existsSync } from 'node:fs'
import { DatabaseSync } from 'node:sqlite'
import { request } from 'playwright-core'
import { withHost } from './runtime.mjs'
import { api, secret } from './live.mjs'
import { center } from './center-fixture.mjs'

const encode = v => Buffer.from(JSON.stringify(v)).toString('base64url')
function envelope(privateKey, kid, operation, body, fields = {}) {
  const now = Date.now()
  const header = { typ: 'matrestra-device-v1+jws', alg: 'EdDSA', kid }
  const payload = { version: 1, operation, id: secret(), correlation: secret(), capability: 1, keyVersion: 1,
    issuedAt: now, expiresAt: now + 60000, generation: 0, body, ...fields }
  const signed = encode(header) + '.' + encode(payload)
  return { id: payload.id, packet: signed + '.' + sign(null, Buffer.from(signed), privateKey).toString('base64url') }
}

function exchange({ origin, ca }, packet, options = {}) {
  return new Promise((resolve, reject) => {
    const r = post(origin + '/device/v1/exchange', {
      agent: false, method: 'POST', ca, minVersion: 'TLSv1.3', timeout: 10000,
      headers: { 'Content-Type': 'application/jose' }, ...options,
    }, response => {
      const trusted = response.socket.authorized && response.socket.getProtocol() === 'TLSv1.3'
      const chunks = []
      response.on('data', chunk => chunks.push(chunk))
      response.once('end', () => resolve({ response, trusted, data: Buffer.concat(chunks) }))
      response.once('error', reject)
    })
    r.once('timeout', () => r.destroy(new Error('device timeout')))
    r.once('error', reject)
    r.end(packet)
  })
}

let temporaryRoot
const owner = { request: await request.newContext() }
const editor = { request: await request.newContext() }
try {
  await withHost('', async (url, code, runtime) => {
    const { ca, root, origin } = runtime
    temporaryRoot = root
    assert.ok(ca.length > 0 && origin.startsWith('https://127.0.0.1:'))
    execFileSync('openssl', ['verify', '-purpose', 'sslserver', '-verify_ip', '127.0.0.1', '-CAfile', 'server.pem', 'server.pem'],
      { cwd: root, stdio: 'pipe' })
    await assert.rejects(exchange(runtime, 'empty', { ca: [] }), err => err.code === 'DEPTH_ZERO_SELF_SIGNED_CERT')
    await assert.rejects(exchange(runtime, 'empty', { minVersion: 'TLSv1.2', maxVersion: 'TLSv1.2' }),
      err => err.code === 'ERR_SSL_TLSV1_ALERT_PROTOCOL_VERSION' || err.code === 'EPROTO' && /alert protocol version/i.test(err.message))
    const wrongPort = await fetch(url + '/device/v1/exchange', { method: 'POST' })
    assert.equal(wrongPort.status, 404)
    console.log('Verified certificate purpose and host, TLS 1.3 floor, trust and management separation')

    const fixture = await center(owner, editor, url, code)
    const { publicKey, privateKey } = generateKeyPairSync('ed25519')
    const target = await fixture.install(publicKey.export({ format: 'jwk' }).x, '互通终端')
    const key = await fixture.issue(3600)
    const { enrollment, device, software } = target
    const secrets = [key.key, enrollment.code, code]
    const checkProjection = obj => {
      const rendered = JSON.stringify(obj)
      for (const value of secrets) assert.ok(!rendered.includes(value), 'credential in a public projection')
    }
    async function expect(q, code, correlated = true) {
      const { response, trusted, data } = await exchange(runtime, q.packet)
      assert.ok(trusted && data.length <= 16384)
      assert.equal(response.headers['cache-control'], 'no-store')
      assert.equal(response.statusCode, 200)
      const r = JSON.parse(data)
      assert.equal(r.version, 1)
      assert.ok(r.code === code, 'unexpected outcome for ' + code)
      assert.ok(r.id !== q.id && (!correlated || r.correlation === q.id))
      if (code !== 'ok') {
        assert.ok(Object.keys(r).every(k => ['version', 'id', 'correlation', 'serverTime', 'code'].includes(k)))
      }
      checkProjection(r)
      return r
    }
    const register = 'enroll.' + enrollment.code.split('.')[0]
    const identity = 'device.' + device.id
    const enroll = body => envelope(privateKey, register, 'enroll', body)
    const original = enroll(enrollment)
    await expect(envelope(generateKeyPairSync('ed25519').privateKey, register, 'enroll', enrollment), 'authentication_denied', false)
    await expect(enroll({ ...enrollment, space: secret() }), 'authentication_denied')
    await expect(enroll({ ...enrollment, typeId: secret() }), 'authentication_denied')
    await expect(enroll({ ...enrollment, software: { ...software, releaseId: secret() } }), 'business_denied')
    const admitted = await expect(original, 'ok')
    assert.ok(admitted.deviceId === device.id && !admitted.session && admitted.state === 'active')
    await expect(enroll(enrollment), 'authentication_denied')
    await expect(original, 'already_consumed')
    const signed = (op, body = {}, fields) => envelope(privateKey, identity, op, body, fields)
    const expired = Date.now() - 1000
    await expect(signed('probe', {}, { issuedAt: expired - 30000, expiresAt: expired }), 'message_expired', false)
    await expect(signed('probe', {}, { version: 0 }), 'invalid_message', false)
    const probe = await expect(signed('probe'), 'ok')
    const online = await expect(signed('connect', { nonce: probe.body.nonce }, { generation: probe.generation }), 'ok')
    const live = { session: online.session, generation: online.generation }
    assert.equal(online.idleUntil - online.serverTime, 900000)
    await expect(signed('connect', { nonce: probe.body.nonce }, { generation: probe.generation }), 'authentication_denied')
    const claim = { ...software, key: key.key, requestId: secret() }
    await expect(signed('activate', { ...claim, deviceId: device.id }, live), 'invalid_message')
    const activation = signed('activate', claim, live)
    const first = await expect(activation, 'ok')
    assert.ok(first.body.bindingId && first.body.generation === 1 && first.body.expiresAt >= first.serverTime + 3600000)
    const repeat = await expect(signed('activate', claim, live), 'ok')
    assert.ok(repeat.body.bindingId === first.body.bindingId && repeat.body.expiresAt === first.body.expiresAt)
    await expect(signed('renew', {}, live), 'ok')
    const info = await fixture.detail(key.id)
    assert.equal(info.bindings.length, 1)
    assert.equal(info.license.revision, 2)
    assert.equal(info.license.expiresAt, first.body.expiresAt)
    checkProjection(info)
    console.log('Verified possession, enrollment scope, nonce, expiry, strict body, activation retry and session isolation')

    await runtime.restart()
    await expect(original, 'already_consumed')
    await expect(activation, 'already_consumed')
    await expect(signed('renew', {}, live), 'ok')
    await fixture.manage(target, 'offline')
    await expect(signed('renew', {}, live), 'authentication_denied')
    const nextKey = generateKeyPairSync('ed25519').publicKey.export({ format: 'jwk' }).x
    await fixture.manage(target, 'rotate', { publicKey: nextKey, minutes: 5 })
    await expect(signed('probe'), 'authentication_denied', false)
    checkProjection(await api(editor, url, 'devices'))
    const db = new DatabaseSync(join(root, 'db', 'matrestra.sqlite'), { readOnly: true })
    try {
      const audit = db.prepare('SELECT * FROM audit_records').all()
      assert.ok(audit.some(a => a.action === 'identity.device.activate' && a.outcome === 'ok'))
      assert.ok(audit.some(a => a.action === 'identity.device.activate' && a.outcome === 'denied'))
      const all = JSON.stringify(audit)
      for (const credential of [online.session, probe.body.nonce, activation.packet]) {
        assert.ok(!all.includes(credential), 'wire secret in audit')
      }
      checkProjection(audit)
      checkProjection(db.prepare('SELECT * FROM device_last_denials').all())
      assert.equal(db.prepare('SELECT count(*) AS n FROM license_activations').get().n, 1)
    } finally {
      db.close()
    }
    console.log('Verified process restart, durable receipts, forced sign-out, retired key and safe audit fields')
  }, run => run('setup-code'), 'license', { devices: true })
  assert.ok(temporaryRoot && !existsSync(temporaryRoot), 'temporary instance was not cleaned up')
} finally {
  await owner.request.dispose()
  await editor.request.dispose()
}
