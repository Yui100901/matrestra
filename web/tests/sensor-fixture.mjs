import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { generateKeyPairSync } from 'node:crypto'
import { setTimeout as delay } from 'node:timers/promises'
import { api, noOverflow, secret } from './live.mjs'
import { commands } from './commerce.mjs'
import { envelope, exchange } from './device-wire.mjs'

export const sensorModules = ['catalog', 'nodes', 'identity', 'https', 'telemetry', 'events', 'notices']
// A second invocation with the complete build must exercise exactly the
// same enabled subset. Compare the actual installation before each run.
export function deviceAssembly(slim) {
  const tag = process.argv[2] ?? slim
  assert.ok(tag === slim || tag === 'complete', 'unsupported device test build')
  return tag
}

export async function checkDeviceModules(admin, url, tag, ...extra) {
  const actual = await api(admin, url, 'modules')
  const expected = JSON.parse(readFileSync(new URL('../assemblies/'+tag+'.json',import.meta.url),'utf8'))
  const names = list => list.map(m => m.id).sort()
  assert.deepEqual(names(actual), names(expected), 'installed modules')
  const enabled = names(actual.filter(m => m.state === 'enabled'))
  assert.deepEqual(enabled, ['platform','iam',...sensorModules,...extra].sort(), 'enabled modules')
  console.log(tag, 'installed', actual.length, 'enabled', enabled.join(','))
}

export const registrarPoints = ['identity.read', 'identity.enroll', 'nodes.types', 'nodes.define', 'nodes.create', 'nodes.read']
export const sensorSchema = {
  properties: [{ key: 'temperature', type: 'number', unit: '℃', freshSeconds: 120 },
    { key: 'brightness', type: 'integer', unit: '%', minimum: 0, maximum: 100 },
    { key: 'humidity', type: 'number', unit: '%', freshSeconds: 1 }],
  events: [{ key: 'alert', fields: [{ key: 'hot', type: 'boolean', required: true }] }],
  actions: [],
}

// All addresses and one-time credentials come from the temporary host.
export async function sensor(page, password, runtime, url, definition, name) {
  const node = await api(page, url, 'nodes/save', {
    change: { action: 'create', name, typeId: definition.id, version: 1, endpoints: [] },
  })
  return connectSensor(page, password, runtime, url, node)
}

// Rotate an existing node in place, leaving the first test client intact
// so old-session rejections can be checked against the same host.
export async function connectSensor(page, password, runtime, url, node, revision = 0) {
  const { publicKey, privateKey } = generateKeyPairSync('ed25519')
  const { space } = await api(page, url, 'me')
  const save = commands(page, url, password)
  const invite = await save('devices', { action: revision ? 'rotate' : 'enroll', revision, nodeId: node.id, nodeRevision: node.revision,
    publicKey: publicKey.export({ format: 'jwk' }).x, minutes: 10 })
  async function send(q, expected = 'ok', operation = 'identity', sampledAt, retiredKey = false) {
    const { response, data, trusted } = await exchange(runtime, q.packet)
    assert.ok(trusted && response.statusCode === 200)
    const r = JSON.parse(data)
    // An unknown key is rejected before the request ID can be trusted.
    assert.equal(r.correlation, retiredKey ? '' : q.id)
    // Keep signed payloads, one-time codes and device sessions out of CI logs.
    const timing = Number.isFinite(sampledAt) ? ', serverTime - sampledAt = ' + (r.serverTime - sampledAt) + ' ms' : ''
    assert.equal(r.code, expected, operation + ' expected ' + expected + ', received ' + r.code + timing)
    return r
  }
  const { keyVersion } = invite.device
  await send(envelope(privateKey, 'enroll.' + invite.code.split('.')[0], 'enroll',
    { space: space.id, code: invite.code, typeId: node.typeId }, { keyVersion }))
  const sign = (op, body, fields) => envelope(privateKey, 'device.' + invite.device.id, op, body, { keyVersion, ...fields })
  let live
  async function reconnect() {
    const probe = await send(sign('probe', {}))
    live = await send(sign('connect', { nonce: probe.body.nonce }, { generation: probe.generation }))
  }
  await reconnect()
  const call = async (op, body, expected, retiredKey = false) => {
    const request = sign(op, body, { session: live.session, generation: live.generation })
    return (await send(request, expected, op === 'action' ? 'action/' + body?.mode : op, body?.sampledAt, retiredKey)).body
  }
  let sequence = 0
  const report = async (key, value, fields = {}, op = 'property') => {
    const sample = { id: secret(), key, value, sequence: ++sequence, quality: 'good', sampledAt: Date.now(), ...fields }
    // On Windows the Node and Go wall clocks can differ by a clock tick.
    // Keep the actual sample time and allow a tick of transit before signing.
    if (process.platform === 'win32') await delay(20)
    return call(op, sample)
  }
  return { node, call, report, reconnect, deviceId: invite.device.id, generation: () => live.generation }
}

export async function eventually(read, matches, message) {
  for (let i = 0; i < 100; i++) {
    const value = await read()
    if (matches(value)) return value
    await delay(100)
  }
  assert.fail(message)
}

export async function checkPreflight(page, name, target) {
  const old = page.viewportSize()
  const trigger = page.getByRole('button', { name, exact: true })
  const bounds = []
  for (const width of [320, 390, 768, 1280]) {
    await page.setViewportSize({ width, height: 844 })
    await page.evaluate(() => window.scrollTo(0, 0))
    await noOverflow(page)
    const metrics = await trigger.evaluate(el => {
      const box = el.getBoundingClientRect()
      const label = document.getElementById(el.getAttribute('aria-describedby'))
      return { top: box.top, bottom: box.bottom, label: label?.innerText }
    })
    assert.ok(metrics.label.includes(target), 'preflight must identify its target')
    bounds.push([width, Math.round(metrics.top), Math.round(metrics.bottom)])
    await trigger.focus()
    const visible = await trigger.evaluate(el => {
      const box = el.getBoundingClientRect()
      return document.activeElement === el && el.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2))
    })
    assert.equal(visible, true, 'focused preflight button is covered')
  }
  console.log(name, 'width/top/bottom', bounds)
  assert.ok(bounds.every(([, , bottom]) => bottom <= 844), 'preflight should fit on the first screen')
  await page.setViewportSize(old)
}
