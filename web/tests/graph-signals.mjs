// Complete assembly. Exercise the product UI, HTTPS ingestion, graph worker
// and durable inbox together, without a running interactive log reader.
import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, text } from './live.mjs'
import { eventually, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

const browser = await launch()
try {
  await withHost('dist-complete', async (url, code, runtime) => {
    const owner = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
    page.setDefaultTimeout(18000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(owner, url, code)
    await enable(owner, url, ...sensorModules, 'services', 'logs', 'engine')
    const user = await member(owner, page, url, 'signal-test', '模拟值班人')
    await assign(owner, url, user.id, '模拟联动', [...registrarPoints, 'telemetry.read', 'telemetry.history', 'telemetry.events',
      'logs.read', 'logs.filter', 'logs.create', 'logs.manage', 'logs.collect', 'events.read', 'events.subscribe', 'notices.read',
      'engine.create', 'engine.edit', 'engine.read', 'engine.publish', 'engine.run'])
    const definition = await api(page, url, 'nodes/types/publish', {
      definition: { name: '模拟探头', kind: 'device', schema: { ...sensorSchema,
        events: [{ key: 'log', fields: ['level', 'message', 'code'].map(key => ({ key, type: 'string', required: true, maxLength: 150 })) }] } },
    })
    const { node, report } = await sensor(page, user.password, runtime, url, definition, '温控探头')
    await page.goto(url + '/console/logs')
    await button(page, '设置第一个来源').click()
    await field(page, '来源名称').fill('探头日志')
    const consent = page.getByRole('checkbox', { name: /允许执行图将匹配/ })
    const devices = '**/api/v1/telemetry/nodes'
    await page.route(devices, r => r.fulfill({ status: 403, json: { code: 'permission_denied' } }), { times: 1 })
    await choose(page, '来源类型', '设备')
    await page.getByText(/当前账号无权查询设备/).waitFor()
    assert.equal(await page.getByRole('combobox', { name: '可选目标' }).count(), 0)
    assert.ok(await consent.isDisabled())
    await page.getByRole('switch', { name: '允许采集' }).click()
    await consent.check()
    await choose(page, '来源类型', '服务观测')
    await page.route(devices, r => r.fulfill({ status: 503, json: { code: 'unavailable' } }), { times: 1 })
    await choose(page, '来源类型', '设备')
    await page.getByText(/设备列表读取失败/).waitFor()
    assert.ok(!await consent.isChecked(), 'changing source must reset consent')
    await button(page, '重试').click()
    await choose(page, '可选目标', '温控探头 · ' + node.id.slice(-8))
    await field(page, '采集位置').fill('log')
    assert.ok(!await consent.isChecked())
    await consent.check()
    await noOverflow(page)
    await button(page, '保存并启用').click()
    await page.getByRole('dialog').getByText(/匹配的设备事件可通过执行图发送到你的站内收件箱/).waitFor()
    await acknowledge(page, '/logs/review')
    await text(page, '采集人接收通知').waitFor()
    const [source] = (await api(page, url, 'logs')).items
    const reference = source.id + '@' + source.revision
    assert.equal(source.notifyCollector, true)
    await button(page, '复制日志源及修订').waitFor()
    await noOverflow(page)
    await button(page, '设置').click()
    assert.ok(!await consent.isChecked(), 'each collector must opt in')
    await button(page, '取消').click()

    const catalog = await api(page, url, 'engine/steps')
    const signal = (id, type, inputs, x) => ({ id, type, version: 1, x, y: 0,
      inputs: Object.entries(inputs).map(([name, value]) => ({ name, value })) })
    const quality = signal('quality', 'telemetry.quality', { node: node.id + '@' + node.revision, field: 'temperature', seconds: '60' }, 210)
    const logs = signal('window', 'logs.window', { source: reference, seconds: '90', limit: '3', level: 'ERROR',
      contains: 'overheat', notify: 'collector' }, 420)
    const end = { id: 'end', type: 'engine.end', version: 1, outputs: [], inputs: [], x: 630, y: 0 }
    for (const step of [quality, logs]) {
      const spec = catalog.find(v => v.type === step.type)
      assert.equal(spec.version, 1)
      for (const port of spec.outputs) {
        end.outputs.push(port)
        end.inputs.push({ name: port.name, from: step.id, port: port.name })
      }
    }
    const nodes = [{ id: 'start', type: 'engine.start', version: 1, sources: ['MANUAL'], x: 0, y: 0 }, quality, logs, end]
    const draft = { nodes, edges: nodes.slice(1).map((v, i) => ({ from: nodes[i].id, to: v.id })) }
    const name = '质量与日志联动'
    const { id, revision } = await api(page, url, 'engine/save', { name, draft })
    const { plan, issues } = await api(page, url, 'engine/preview', { id, revision, name, draft })
    assert.ok(plan?.digest, JSON.stringify(issues))
    await page.goto(url + '/console/engine?graph=' + id)
    await button(page, '节点 window').click()
    assert.equal(await field(page, '固定值 source').inputValue(), reference)
    assert.equal(await field(page, '固定值 contains').inputValue(), 'overheat')
    assert.equal(await field(page, '执行次数').count(), 0)
    await noOverflow(page)
    await api(page, url, 'engine/publish', { id, revision, digest: plan.digest })
    await report('temperature', 35)
    const marker = secret()
    await report('log', { level: 'ERROR', message: 'password=' + marker, code: 'Overheat' }, {}, 'event')
    async function run(delivery) {
      const r = await api(page, url, 'engine/start', { id, version: 1, entry: 'start', key: secret(), inputs: [] })
      const detail = await eventually(() => api(page, url, 'engine/progress', { id: r.id }), d => d.run.status !== 'running', 'graph timed out')
      assert.equal(detail.run.status, 'success')
      assert.equal(detail.attempts.length, 2)
      assert.ok(!JSON.stringify(detail).includes(marker))
      assert.deepEqual(Object.fromEntries(detail.steps.find(s => s.node === 'end').outputs.map(o => [o.name, o.value])),
        { quality: 'good', fresh: 'true', count: '1', matched: 'true', delivery })
    }
    await run('sent')
    await run('duplicate')
    const inbox = await api(page, url, 'notices/list', { nodeId: node.id })
    assert.equal(inbox.items.length, 1)
    assert.ok(!JSON.stringify(inbox).includes(marker))
    assert.deepEqual(errors, [])
    console.log('390 px device denial, retry, source consent reset and graph inputs, HTTPS property + log, two worker runs and one redacted notice passed')
  }, run => run('setup-code'), 'complete', { devices: true })
} finally {
  await browser.close()
}
