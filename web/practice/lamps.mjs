// Development-only device peers. No URL, key, target or database comes from the caller.
import assert from 'node:assert/strict'
import { request } from 'playwright-core'
import { api, assign, enable, member, secret } from '../tests/live.mjs'
import { withHost } from '../tests/runtime.mjs'
import { registrarPoints, sensor, sensorModules } from '../tests/sensor-fixture.mjs'

const brightness = { key: 'brightness', type: 'integer', unit: '%', minimum: 0, maximum: 100 }
const schema = {
  properties: [{ ...brightness, freshSeconds: 60 }], events: [],
  actions: [{ key: 'dim', access: 'free', confirm: 'brightness', risk: 'normal', retrySafe: true,
    inputs: [{ ...brightness, required: true }], outputs: [] }],
}

async function lamp(peer, level) {
  let enabled = true
  let recoverAt = 0
  let delayed = false
  let pending
  let reportedAt
  let last = '已接入并上报'
  const report = async () => {
    const value = await peer.report('brightness', level)
    assert.equal(value.disposition, 'current')
    reportedAt = Date.now()
  }
  await report()

  async function reconnect() {
    await peer.reconnect()
    await report()
    enabled = true
    recoverAt = 0
    last = '已重新认证并上报'
  }

  async function tick() {
    const now = Date.now()
    if (!enabled) {
      if (recoverAt && now >= recoverAt) await reconnect()
      return
    }
    if (pending) {
      if (now < pending.at) return
      const { status } = await peer.call('action', { mode: 'result',
        result: { ...pending.received, outcome: 'succeeded', outputs: {} } })
      pending = undefined
      await report()
      last = status.state === 'unknown' ? '回执迟到，请在设备动作中核对' : '已回执并上报亮度'
      return
    }
    if (now - reportedAt >= 20000) await report()
    const { command } = await peer.call('action', { mode: 'pull' })
    if (!command) return
    const { operationId, target, generation, attempt, inputs, deviceId, action, deadline } = command
    assert.ok(target === peer.node.id && deviceId === peer.deviceId && generation === peer.generation())
    assert.ok(action === 'dim' && Number.isInteger(inputs.brightness) &&
      inputs.brightness >= 0 && inputs.brightness <= 100 && deadline > Date.now())
    const received = { operationId, target, generation, attempt }
    await peer.call('action', { mode: 'received', received })
    level = inputs.brightness
    pending = { received, at: delayed ? deadline + 750 : Date.now() + 400 }
    last = delayed ? '亮度已改变，超时后再回执' : '已送达，等待回执'
    delayed = false
  }

  // Serialize wire traffic per lamp. A click cannot invalidate a command
  // between pull and receipt, and an interrupted command is never replayed.
  let running = Promise.resolve()
  function perform(op) {
    running = running.then(async () => {
      if (op === 'tick') return tick()
      if (pending) return
      if (op === 'late' && enabled) delayed = !delayed
      if (op === 'reconnect' && !enabled) return reconnect()
      if (op === 'offline' && enabled) {
        await peer.call('disconnect', {})
        enabled = false
        delayed = false
        recoverAt = Date.now() + 15000
        last = '已断开会话'
      }
    }).catch(() => {
      pending = undefined
      recoverAt = 0
      delayed = enabled = false
      last = '通信中断，请重新接入并核对原动作'
    })
    return running
  }
  let timer
  let stopped = false
  async function poll() {
    await perform('tick')
    if (!stopped) timer = setTimeout(poll, 650)
  }
  void poll()
  return {
    snapshot: () => ({ id: peer.node.id, name: peer.node.name, device: peer.deviceId, generation: peer.generation(),
      level, online: enabled, last, delayed, recoverAt, pendingUntil: pending?.at ?? 0, reportedAt }),
    perform,
    async stop() {
      stopped = true
      clearTimeout(timer)
      await running
    },
  }
}

async function provision(url, code, runtime, context, lamps) {
  const admin = { request: await request.newContext() }
  const setup = { request: await request.newContext() }
  const space = 'lamp-lab'
  try {
    const owner = { space, handle: 'owner', password: secret() }
    await api(admin, url, 'setup', { ...owner, code, displayName: '练习管理员', name: '本机灯光练习室', business: [] })
    await api(admin, url, 'login', owner)
    await enable(admin, url, ...sensorModules, 'actions', 'batches')
    const installer = await member(admin, setup, url, 'installer', '练习室安装员', space)
    await assign(admin, url, installer.id, '登记练习灯', [...registrarPoints, 'nodes.manage', 'nodes.groups'])
    const type = await api(setup, url, 'nodes/types/publish', { definition: { name: '练习调光灯', kind: 'device', schema } })
    for (const [name, level] of [['窗边灯', 25], ['桌面灯', 50], ['门口灯', 75]]) {
      const device = await sensor(setup, installer.password, runtime, url, type, name)
      lamps.push(await lamp(device, level))
    }
    const group = { name: '练习室照明', members: lamps.map(v => ({ id: v.snapshot().id, revision: 1, sceneRole: '照明' })) }
    const { token } = await api(setup, url, 'nodes/groups/review', { group, proof: { password: installer.password } })
    await api(setup, url, 'nodes/groups/save', { group, token })
    const actor = await member(admin, context, url, 'operator', '灯光练习员', space)
    await assign(admin, url, actor.id, '练习调光和复核', ['nodes.read', 'nodes.groups', 'nodes.manage', 'identity.read',
      'catalog.read', 'telemetry.read', 'telemetry.history', 'actions.read', 'actions.run', 'actions.reconcile',
      'batches.read', 'batches.run'])
    return actor.password
  } finally {
    await Promise.all([admin.request.dispose(), setup.request.dispose()])
  }
}

export async function withRoom(build, context, use) {
  if (process.env.MATRESTRA_BIN) throw new Error('The practice host must be built from this checkout')
  return withHost(build, async (url, code, runtime) => {
    const lamps = []
    try {
      const password = await provision(url, code, runtime, context, lamps)
      const list = () => lamps.map(l => l.snapshot())
      async function control(index, op) {
        assert.ok(Number.isInteger(index) && index >= 0 && index < lamps.length)
        assert.ok(['offline', 'reconnect', 'late'].includes(op))
        await lamps[index].perform(op)
        return list()
      }
      return await use({ url, password, list, control }, runtime.root)
    } finally {
      await Promise.all(lamps.map(v => v.stop()))
    }
  }, run => run('setup-code'), 'iot', { devices: true })
}
