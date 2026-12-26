import assert from 'node:assert/strict'
import { api, assign, bootstrap, enable, member, secret } from './live.mjs'
import { adminPoints, commands, product } from './commerce.mjs'

export const centerModules = ['catalog', 'nodes', 'identity', 'https', 'products', 'licenses']

// Provision using only the public management API. The test harness issues
// a fresh bootstrap code and generates all keys in its own temporary root.
export async function center(admin, editor, url, code, { name = '绘图软件', version = '1.0', features } = {}) {
  await bootstrap(admin, url, code)
  await enable(admin, url, ...centerModules)
  const enabled = (await api(admin, url, 'modules')).filter(m => m.state === 'enabled').map(m => m.id).sort()
  assert.deepEqual(enabled, ['platform', 'iam', ...centerModules].sort())
  const operator = await member(admin, editor, url, 'registrar', '登记和签发人员')
  await assign(admin, url, operator.id, '授权中心操作', [...adminPoints, 'identity.read', 'identity.enroll', 'identity.rotate',
    'identity.offline', 'identity.ban', 'identity.revoke', 'nodes.types', 'nodes.define', 'nodes.create', 'nodes.read'])
  const save = commands(editor, url, operator.password)
  const { space } = await api(editor, url, 'me')
  const definition = await api(editor, url, 'nodes/types/publish', {
    definition: { name: '桌面软件', kind: 'software', schema: { properties: [], events: [], actions: [] } },
  })
  let p = await product(save, name, features)
  const read = () => api(editor, url, 'products/detail', { id: p.id })
  const change = async (action, fields) => {
    p = await save('products', { id: p.id, revision: p.revision, action, ...fields })
  }
  await change('draft', { label: version })
  const releaseId = (await read()).releases[0].id
  await change('publish', { releaseId })

  const install = async (publicKey, name) => {
    const node = await api(editor, url, 'nodes/save', {
      change: { action: 'create', name, typeId: definition.id, version: 1, endpoints: [] },
    })
    const invite = await save('devices', { action: 'enroll', nodeId: node.id, nodeRevision: node.revision,
      publicKey, minutes: 10 })
    await change('install', { releaseId, deviceId: invite.device.id })
    const installation = (await read()).installations.find(i => i.deviceId === invite.device.id)
    const software = { installationId: installation.id, releaseId }
    return { device: invite.device, node, software, enrollment: { space: space.id, code: invite.code, typeId: definition.id, software } }
  }
  const manage = async (target, action, options = {}) => {
    const d = (await api(editor, url, 'devices')).find(v => v.id === target.device.id)
    const change = { action, revision: d.revision, nodeId: d.node.id, nodeRevision: d.node.revision, ...options }
    if (['offline', 'ban', 'unban', 'revoke'].includes(action)) {
      const { token } = await api(editor, url, 'devices/review', { change })
      return api(editor, url, 'devices/apply', { change, token })
    }
    return save('devices', change)
  }
  const issue = async (durationSeconds, bindingLimit = 3, seatLimit = 2) => {
    const result = await save('licenses', { action: 'issue', productId: p.id, requestId: secret(), count: 1,
      terms: { durationSeconds, bindingLimit, seatLimit, entitlements: ['pro'] } })
    assert.ok(result.keys.length === 1)
    return result.keys[0]
  }
  const detail = id => api(editor, url, 'licenses/detail', { id, productId: p.id })
  return { install, issue, detail, manage, operator, productId: p.id, save, change, read }
}
