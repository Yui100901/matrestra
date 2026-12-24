import assert from 'node:assert/strict'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check, enable, field, member, noOverflow, secret, settledDialog, text } from './live.mjs'
import { checkDeviceModules, deviceAssembly, eventually, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

const tag = deviceAssembly('sensors')
const browser = await launch()
try {
  await withHost('dist-' + tag, async (url, code, runtime) => {
    recordBuild(tag, runtime)
    const admin = await browser.newPage()
    const operator = await browser.newPage({ viewport: { width: 320, height: 840 } })
    const reader = await browser.newPage()
    const errors = []
    for (const page of [operator, reader]) {
      page.setDefaultTimeout(9000)
      page.on('pageerror', err => errors.push(err.name))
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules)
    await checkDeviceModules(admin, url, tag)
    const writer = await member(admin, operator, url, 'observer', '值班人员')
    const limited = await member(admin, reader, url, 'reporter', '事件只读')
    await assign(admin, url, writer.id, '设备观测', [...registrarPoints, 'telemetry.read', 'telemetry.desire',
      'telemetry.history', 'telemetry.events', 'events.read', 'events.manage', 'events.subscribe', 'notices.read'])
    await assign(admin, url, limited.id, '事件查看', ['telemetry.events'])
    const type = await api(operator, url, 'nodes/types/publish', {
      definition: { name: '会议室探头', kind: 'device', schema: { ...sensorSchema,
        properties: [...sensorSchema.properties, { key: 'lux', type: 'integer', unit: 'lx' }] } },
    })
    const { node, report } = await sensor(operator, writer.password, runtime, url, type, '东会议室')
    assert.equal((await report('brightness', 35)).disposition, 'current')
    assert.equal((await report('brightness', 90, { retained: true })).disposition, 'history')
    assert.equal((await report('humidity', 55, { sampledAt: Date.now() - 2000 })).disposition, 'history')
    assert.equal((await report('humidity', 50)).disposition, 'current')
    await report('lux', 177)
    assert.equal((await report('alert', { hot: true }, {}, 'event')).disposition, 'event')
    await operator.goto(url + '/console/telemetry')
    const card = key => operator.getByRole('article', { name: key })
    await button(card('brightness'), '记录期望值').click()
    const dialog = await settledDialog(operator)
    await field(dialog, '期望值').fill('101')
    await text(dialog, '亮度不能超过 100%').waitFor()
    assert.ok(await button(dialog, '保存期望值').isDisabled())
    await field(dialog, '期望值').fill('60')
    await noOverflow(operator)
    await button(dialog, '保存期望值').click()
    await text(card('brightness'), '状态待确认').waitFor()
    const values = await card('brightness').locator('dd').allTextContents()
    assert.deepEqual(values, ['35%', '60%'])
    await text(card('humidity'), '已过期').waitFor()
    await noOverflow(operator)
    await button(operator, '历史样本').click()
    await text(operator, '仅存档 · 保留消息').waitFor()
    for (const name of ['亮度', 'brightness', 'lux']) {
      await field(operator, '筛选字段键').fill(name)
      const response = operator.waitForResponse('**/api/v1/telemetry/history')
      await button(operator, '查询记录').click()
      const result = await response
      const key = name === '亮度' ? 'brightness' : name
      assert.equal(result.request().postDataJSON().key, key)
      const { items } = await result.json()
      assert.deepEqual(items.map(v => v.key), key === 'lux' ? ['lux'] : ['brightness', 'brightness'])
      await text(operator, key === 'lux' ? '177lx' : '35%').waitFor()
    }
    await noOverflow(operator)
    await reader.goto(url + '/console/telemetry')
    await text(reader, '{"hot":true}').waitFor()
    assert.equal(await button(reader, '实际与期望').count(), 0)
    assert.equal(await button(reader, '告警与订阅').count(), 0)
    await api(reader, url, 'telemetry/read', { id: node.id }, 403)
    await api(reader, url, 'telemetry/history', { nodeId: node.id }, 403)
    await api(reader, url, 'notices/list', { nodeId: node.id }, 403)
    await button(operator, '告警与订阅').click()
    await button(operator, '设置告警窗口').click()
    const editor = await settledDialog(operator)
    await field(editor, '持续秒数').fill('1')
    await noOverflow(operator)
    await button(editor, '保存窗口').click()
    await text(operator, '等候新样本').waitFor()
    await button(operator, '订阅此字段').click()
    await button(operator, '取消订阅').waitFor()
    const hot = { id: secret(), sequence: 100, sampledAt: Date.now() }
    assert.equal((await report('temperature', 31, hot)).disposition, 'current')
    assert.ok((await report('temperature', 31, hot)).duplicate)
    const notices = () => api(operator, url, 'notices/list', { nodeId: node.id })
    await eventually(notices, page => page.items.length === 1, 'expected one sustained alarm')
    await button(operator, '刷新窗口').click()
    await text(operator, '告警中').waitFor()
    await check(operator, '仅看我的订阅').check()
    await text(operator, '持续超限').waitFor()
    await noOverflow(operator)
    await button(operator, '站内通知').click()
    await button(operator, '标为已读').click()
    await operator.getByText(/^已读 · /).waitFor()
    await noOverflow(operator)
    assert.ok((await notices()).items[0].readAt)
    await operator.setViewportSize({ width: 1366, height: 768 })
    await report('brightness', 60)
    await button(operator, '实际与期望').click()
    await text(card('brightness'), '回报已确认').waitFor()
    await noOverflow(operator)
    assert.deepEqual(errors, [])
    const notice = (await notices()).items[0]
    assert.ok(notice.id && notice.eventId && notice.kind === 'sustained')
    console.log(tag, 'event', notice.eventId, 'notice', notice.id)
    console.log('Sensor HTTPS, actual 35 and target 60, event-only role, expiry, threshold, retry, inbox, confirmation and 320px passed')
  }, run => run('setup-code'), tag, { devices: true })
} finally {
  await browser.close()
}
