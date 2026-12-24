import assert from 'node:assert/strict'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, enable, field, member, noOverflow, text } from './live.mjs'
import { checkDeviceModules, deviceAssembly, eventually, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

const tag = deviceAssembly('iot')
const browser = await launch()
try {
  await withHost('dist-' + tag, async (url, code, runtime) => {
    recordBuild(tag, runtime)
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 850 } })
    const reader = await browser.newPage()
    const errors = []
    for (const p of [page, reader]) {
      p.on('pageerror', err => errors.push(err.name))
      p.setDefaultTimeout(15000)
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules, 'actions', 'batches')
    await checkDeviceModules(admin, url, tag, 'actions', 'batches')
    const actor = await member(admin, page, url, 'runner', '值班员')
    const viewer = await member(admin, reader, url, 'viewer', '只读员')
    await assign(admin, url, actor.id, '群控值班', [...registrarPoints, 'nodes.manage', 'nodes.groups',
      'actions.read', 'actions.run', 'batches.read', 'batches.run'])
    await assign(admin, url, viewer.id, '群控记录', ['nodes.read', 'batches.read', 'actions.read'])
    const request = (name, data, status) => api(page, url, name, data, status)
    const schema = { ...sensorSchema, actions: [
      { key: 'dim', risk: 'normal', retrySafe: true, access: 'free', confirm: 'brightness', outputs: [],
        inputs: [{ key: 'brightness', required: true, type: 'integer', minimum: 0, maximum: 100, unit: '%' }] },
    ] }
    const type = await request('nodes/types/publish', { definition: { name: '灯组终端', kind: 'device', schema } })
    const lamps = new Map()
    for (const label of ['前排灯', '后排灯']) {
      const dev = await sensor(page, actor.password, runtime, url, type, label)
      lamps.set(dev.node.id, dev)
    }
    const offline = await request('nodes/save', { change: {
      action: 'create', name: '离线灯', typeId: type.id, version: 1, endpoints: [],
    } })
    const group = { name: '演示厅', members: [...lamps.keys(), offline.id].map(id => ({ id, revision: 1, sceneRole: '照明' })) }
    const { token } = await request('nodes/groups/review', { group, proof: { password: actor.password } })
    await request('nodes/groups/save', { group, token })
    await page.goto(url + '/console/batches')
    await button(page, '冻结当前成员').click()
    await field(page, 'brightness').fill('110')
    assert.ok(await button(page, '预检群组动作').isDisabled())
    await field(page, 'brightness').fill('55')
    await field(page, '每批台数').fill('1')
    await field(page, '单台超时秒数').fill('90')
    await button(page, '预检群组动作').click()
    await text(page, '设备离线').waitFor()
    const commit = () => button(page, '复核并下发')
    assert.ok(await commit().isDisabled())
    const exclude = page.getByRole('checkbox', { name: /我已核对并同意排除/ })
    assert.ok((await exclude.locator('..').locator('..').innerText()).includes(offline.id))
    await exclude.check()
    await noOverflow(page)
    await commit().click()
    await noOverflow(page)
    await apply(page, actor.password)
    await text(page, '等待投递').waitFor()
    const history = () => request('batches/list', {})
    const first = (await history()).items[0]
    const read = () => request('batches/get', { id: first.id })
    const admitted = await read()
    const [a, b] = admitted.items.filter(row => row.wave)
    assert.deepEqual([a.wave, b.wave, a.state, b.state], [1, 2, 'queued', 'waiting'])
    const pull = v => lamps.get(v.nodeId).call('action', { mode: 'pull' })
    const finish = ({ operationId, target, generation, attempt }, outcome) => lamps.get(target).call('action', {
      mode: 'result', result: { operationId, target, generation, attempt, outcome, ...(outcome === 'succeeded' ? { outputs: {} } : {}) },
    })
    // Both restarts reuse the exact database, bind addresses and device session.
    await runtime.crash()
    assert.deepEqual(await pull(b), {})
    const { command } = await pull(a)
    assert.equal(command.operationId, a.operationId)
    assert.equal(command.inputs.brightness, 55)
    await runtime.crash()
    assert.deepEqual(await pull(a), {})
    await finish(command, 'failed')
    await finish(command, 'failed')
    const paused = await eventually(read, v => v.summary.state === 'paused', 'failure threshold')
    assert.equal(paused.summary.reason, 'threshold')
    assert.deepEqual(await pull(b), {})
    // A lost /me/events connection invalidates the current console view.
    // Reopen the durable history after the service comes back.
    await page.goto(url + '/console/batches')
    await button(page, '查看群控记录').click()
    await button(page, '查询群控进度').click()
    await button(page, '继续下一批').click()
    const next = (await pull(b)).command
    assert.equal(next.operationId, b.operationId)
    await finish(next, 'succeeded')
    await lamps.get(b.nodeId).report('brightness', 55)
    const result = await eventually(read, v => v.summary.state === 'finished', 'settlement')
    assert.deepEqual(result.summary.counts, { total: 3, waiting: 0, inFlight: 0, succeeded: 1, failed: 1, skipped: 1, unknown: 0, retryable: 1 })
    await button(page, '查询群控进度').click()
    await text(page, '回报已确认').waitFor()
    await noOverflow(page)
    await reader.goto(url + '/console/batches')
    await text(reader, '执行失败').waitFor()
    assert.equal(await button(reader, '新建群控').count(), 0)
    assert.equal(await reader.getByRole('button', { name: /重新预检失败项/ }).count(), 0)
    await api(reader, url, 'batches/retry', { id: first.id }, 403)
    await page.getByRole('button', { name: /重新预检失败项/ }).click()
    await text(page, '失败重试预检').waitFor()
    assert.equal(await page.locator('main article').count(), 1)
    await commit().click()
    await apply(page, actor.password)
    await text(page, '等待投递').waitFor()
    const retry = (await pull(a)).command
    assert.notEqual(retry.operationId, a.operationId)
    await finish(retry, 'succeeded')
    assert.deepEqual(await pull(b), {})
    assert.deepEqual(await pull(a), {})
    await button(page, '查询群控进度').click()
    await page.getByText(/已结束 · 全部执行成功/).first().waitFor()
    assert.equal((await read()).items.find(v => v.nodeId === a.nodeId).retriedBy, (await history()).items[0].id)
    await noOverflow(page)
    assert.deepEqual(errors, [])
    console.log(tag, 'batch', first.id, 'targets', a.operationId, b.operationId, 'retry', retry.operationId)
    console.log('Frozen batch exclusions, SIGKILL before and after dispatch, no redelivery, threshold, read access and one safe retry passed')
  }, run => run('setup-code'), tag, { devices: true })
} finally {
  await browser.close()
}
