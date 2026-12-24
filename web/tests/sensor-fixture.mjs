import assert from 'node:assert/strict'
import { generateKeyPairSync } from 'node:crypto'
import { setTimeout as delay } from 'node:timers/promises'
import { api, secret } from './live.mjs'
import { commands } from './commerce.mjs'
import { envelope, exchange } from './device-wire.mjs'

export const sensorModules = ['catalog', 'nodes', 'identity', 'https', 'telemetry', 'events', 'notices']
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
  const { publicKey, privateKey } = generateKeyPairSync('ed25519')
  const { space } = await api(page, url, 'me')
  const node = await api(page, url, 'nodes/save', {
    change: { action: 'create', name, typeId: definition.id, version: 1, endpoints: [] },
  })
  const save = commands(page, url, password)
  const invite = await save('devices', { action: 'enroll', nodeId: node.id, nodeRevision: node.revision,
    publicKey: publicKey.export({ format: 'jwk' }).x, minutes: 10 })
  async function send(q, expected = 'ok') {
    const { response, data, trusted } = await exchange(runtime, q.packet)
    assert.ok(trusted && response.statusCode === 200)
    const r = JSON.parse(data)
    assert.equal(r.correlation, q.id)
    assert.equal(r.code, expected)
    return r
  }
  await send(envelope(privateKey, 'enroll.' + invite.code.split('.')[0], 'enroll',
    { space: space.id, code: invite.code, typeId: definition.id }))
  const sign = (op, body, fields) => envelope(privateKey, 'device.' + invite.device.id, op, body, fields)
  const probe = await send(sign('probe', {}))
  const live = await send(sign('connect', { nonce: probe.body.nonce }, { generation: probe.generation }))
  const call = async (op, body, expected) => (await send(sign(op, body, { session: live.session, generation: live.generation }), expected)).body
  let sequence = 0
  const report = (key, value, fields = {}, op = 'property') =>
    call(op, { id: secret(), key, value, sequence: ++sequence, quality: 'good', sampledAt: Date.now(), ...fields })
  return { node, call, report }
}

export async function eventually(read, matches, message) {
  for (let i = 0; i < 100; i++) {
    const value = await read()
    if (matches(value)) return value
    await delay(100)
  }
  assert.fail(message)
}
