import assert from 'node:assert/strict'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'
import { checkDeviceModules, deviceAssembly, eventually, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

const tag = deviceAssembly('sensors')
const browser = await launch()
try {
  await withHost('dist-' + tag, async (url, code, runtime) => {
    recordBuild(tag, runtime)
    const admin = await browser.newPage()
    const controller = await browser.newPage({ viewport: { width: 320, height: 850 } })
    const reader = await browser.newPage()
    const errors = []
    for (const page of [controller, reader]) {
      page.on('pageerror', e => errors.push(e.name))
      page.setDefaultTimeout(12000)
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules, 'actions')
    await checkDeviceModules(admin, url, tag, 'actions')
    const operator = await member(admin, controller, url, 'controller', '设备控制员')
    const viewer = await member(admin, reader, url, 'reader', '核对只读')
    await assign(admin, url, operator.id, '现场控制', [...registrarPoints, 'actions.read', 'actions.run', 'actions.high', 'actions.reconcile'])
    await assign(admin, url, viewer.id, '动作记录', ['actions.read'])
    const schema = { ...sensorSchema, actions: [
      { key: 'dim', confirm: 'brightness', risk: 'normal', access: 'free', outputs: [],
        inputs: [{ key: 'brightness', required: true, type: 'integer', minimum: 0, maximum: 100, unit: '%' }] },
      { key: 'reset', risk: 'high', access: 'free', inputs: [], outputs: [] },
    ] }
    const type = await api(controller, url, 'nodes/types/publish', { definition: { name: '终端灯具', kind: 'device', schema } })
    const { node, call, report } = await sensor(controller, operator.password, runtime, url, type, '会议室顶灯')
    const intent = { nodeId: node.id, nodeRevision: 1, capability: 1, action: 'dim', inputsJson: '{"brightness":60}', timeoutSeconds: 30 }
    await api(reader, url, 'actions/preview', intent, 403)
    for (const extra of [{ target: 'other' }, { url: 'https://example.test' }, { inputsJson: '{"brightness":101}' }]) {
      await api(controller, url, 'actions/preview', { ...intent, ...extra }, 400)
    }
    const list = () => api(controller, url, 'actions/list', { nodeId: node.id })
    assert.equal((await list()).items.length, 0)
    await controller.goto(url + '/console/actions')
    await field(controller, 'brightness').fill('101')
    assert.ok(await button(controller, '预检单台动作').isDisabled())
    await field(controller, 'brightness').fill('60')
    await button(controller, '预检单台动作').click()
    const review = await settledDialog(controller)
    await text(review, '{"brightness":60}').waitFor()
    await noOverflow(controller)
    await button(review, '确认下发').click()
    await text(controller, '排队中').waitFor()
    const current = (await list()).items[0]
    const pull = () => call('action', { mode: 'pull' })
    const { command } = await pull()
    assert.equal(current.id, command.operationId)
    assert.equal(command.inputs.brightness, 60)
    assert.deepEqual(await pull(), {})
    const ref = ({ operationId, target, generation, attempt }) => ({ operationId, target, generation, attempt })
    await call('action', { mode: 'received', received: ref(command) })
    const refresh = () => button(controller, '查询进度').click()
    await refresh()
    await text(controller, '已送达').waitFor()
    await text(controller, '等待结果').waitFor()
    assert.equal(await text(controller, '执行成功').count(), 0)
    const success = v => call('action', { mode: 'result', result: { ...ref(v), outcome: 'succeeded', outputs: {} } })
    await success(command)
    await success(command)
    await refresh()
    await text(controller, '执行成功').waitFor()
    await text(controller, '状态待确认').waitFor()
    await report('brightness', 60)
    await refresh()
    await text(controller, '回报已确认').waitFor()
    await noOverflow(controller)
    await reader.goto(url + '/console/actions')
    await text(reader, '回报已确认').waitFor()
    assert.equal(await button(reader, '预检单台动作').count(), 0)
    await choose(controller, '动作能力', 'reset · 高风险')
    await field(controller, '超时秒数').fill('4')
    await button(controller, '预检单台动作').click()
    await apply(controller, operator.password)
    const lost = (await pull()).command
    assert.equal(lost.action, 'reset')
    await eventually(list, v => v.items[0].state === 'unknown', 'expected timeout')
    assert.equal((await success(lost)).status.state, 'unknown')
    await refresh()
    await text(controller, '结果不明').waitFor()
    await controller.getByText(/迟到回执 · 执行成功/).waitFor()
    await noOverflow(controller)
    await choose(controller, '现场核对结论', '已执行')
    await button(controller, '记录核对结果').click()
    await apply(controller, operator.password)
    await controller.getByText(/人工确认已执行/).waitFor()
    await noOverflow(controller)
    assert.deepEqual(await pull(), {})
    const history = await list()
    assert.equal(history.items.length, 2)
    assert.deepEqual(history.items.map(v => [v.state, v.attempts]), [['unknown', 1], ['succeeded', 1]])
    await controller.goto(url + '/console/devices')
    await button(controller, '接入详情').click()
    await text(controller, '会话有效 · 按请求连接').waitFor()
    await text(controller, '已收到结果回执').waitFor()
    const details = await controller.locator('main').innerText()
    assert.ok(details.includes('HTTPS') && details.includes('会话代次'))
    assert.ok(!details.includes(lost.attempt) && !details.includes(lost.operationId))
    await noOverflow(controller)
    assert.deepEqual(errors, [])
    console.log(tag, 'confirmed', current.id, 'unknown', lost.operationId)
    console.log('Device action preflight, brightness confirmation, HTTPS delivery, read-only view, high-risk proof, timeout and manual reconciliation passed')
  }, run => run('setup-code'), tag, { devices: true })
} finally {
  await browser.close()
}
