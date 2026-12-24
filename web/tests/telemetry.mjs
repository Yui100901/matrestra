import assert from 'node:assert/strict'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check, choose, enable, field, member, noOverflow, secret, settledDialog, text } from './live.mjs'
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
    const grant = await assign(admin, url, writer.id, '设备观测', [...registrarPoints, 'telemetry.read', 'telemetry.desire',
      'telemetry.history', 'telemetry.events', 'events.read', 'events.manage', 'events.subscribe', 'notices.read'])
    await assign(admin, url, limited.id, '事件查看', ['telemetry.events'])
    const type = await api(operator, url, 'nodes/types/publish', {
      definition: { name: '会议室探头', kind: 'device', schema: { ...sensorSchema,
        properties: [...sensorSchema.properties, { key: 'lux', type: 'integer', unit: 'lx' }] } },
    })
    const { node, report, call } = await sensor(operator, writer.password, runtime, url, type, '东会议室')
    await call('property', { id: secret(), key: 'brightness', value: 80, sequence: 1,
      quality: 'good', sampledAt: Date.now() + 60_000 }, 'invalid_message')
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
    assert.equal(await button(reader, '多设备对比').count(), 0)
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
    const center = await sensor(operator, writer.password, runtime, url, type, '中会议室')
    const west = await sensor(operator, writer.password, runtime, url, type, '西会议室')
    await report('brightness', 55)
    await center.report('brightness', 63)
    await west.report('brightness', 55)
    await operator.setViewportSize({ width: 320, height: 850 })
    await operator.goto(url + '/console/telemetry?node=' + node.id)
    await button(operator, '多设备对比').click()
    await text(operator, '1 · 东会议室（基准）').waitFor()
    const selectPeers = operator.getByRole('combobox', { name: '对比设备' })
    for (const peer of [center, west]) {
      await selectPeers.fill(peer.node.name)
      await operator.locator('.ant-select-dropdown:visible').getByText(peer.node.name + ' · ' + peer.node.id, { exact: true }).click()
      await selectPeers.press('Escape')
    }
    await operator.getByRole('combobox', { name: '对比属性 3' }).waitFor()
    await choose(operator, '对比属性 1', '亮度 · brightness (%)')
    await text(operator, '最大差值 8 个百分点').waitFor()
    await operator.getByRole('img', { name: '同单位采样趋势' }).waitFor()
    const cursor = operator.getByRole('slider', { name: '核对采样时刻' })
    await cursor.press('Home')
    const chosen = await cursor.getAttribute('aria-valuetext')
    assert.ok(chosen && await cursor.inputValue() === '0')
    assert.equal(await button(operator, '关联动作').count(), 0)
    await button(operator, '查看原始读数 1').click()
    await text(operator, '仅存档 · 保留消息').waitFor()
    await noOverflow(operator)
    await center.report('brightness', 0, { quality: 'bad' })
    await button(operator, '刷新对比').click()
    await text(operator, '质量未达标 · 不参与').waitFor()
    await text(operator, '最大差值 0 个百分点').waitFor()
    assert.equal(await cursor.getAttribute('aria-valuetext'), chosen, 'refresh must preserve a sample under inspection')
    await center.report('brightness', 55)
    await button(operator, '刷新对比').click()
    await operator.getByText(/最近有效值参与对比 3 \/ 3/).waitFor()
    await text(operator, '最大差值 0 个百分点').waitFor()
    assert.equal(await cursor.getAttribute('aria-valuetext'), chosen)
    // Headless Chrome keeps test tabs visible. Exercise both visibility
    // events explicitly and require a fresh, authorized set of readings.
    const visibility = hidden => operator.evaluate(hidden => {
      if (hidden) Object.defineProperty(document, 'hidden', { configurable: true, value: true })
      else delete document.hidden
      document.dispatchEvent(new Event('visibilitychange'))
    }, hidden)
    await visibility(true)
    await cursor.waitFor({ state: 'detached' })
    await visibility(false)
    await cursor.waitFor()
    assert.equal(await cursor.getAttribute('aria-valuetext'), chosen, 'return to the same comparison must retain the selected sample')
    const [reloaded] = await Promise.all([
      operator.waitForResponse('**/api/v1/telemetry/compare'),
      button(operator, '刷新观测').click(),
    ])
    assert.equal(reloaded.status(), 200)
    await cursor.waitFor()
    assert.equal(await cursor.getAttribute('aria-valuetext'), chosen, 'page refresh must retain the selected sample')
    await button(operator, '跟随最新采样').click()
    assert.notEqual(await cursor.getAttribute('aria-valuetext'), chosen)
    assert.equal(await cursor.inputValue(), await cursor.getAttribute('max'))
    await cursor.press('Home')
    await button(operator, '跟随最新采样').waitFor()
    await choose(operator, '采样时段', '最近 1 小时')
    await text(operator, '最大差值 0 个百分点').waitFor()
    assert.equal(await cursor.inputValue(), await cursor.getAttribute('max'))
    assert.equal(await button(operator, '跟随最新采样').count(), 0)
    await noOverflow(operator)
    // Exercise a direct 403 before the separate /me recheck remounts the
    // workspace. Delay only that account read, letting both requests reach
    // the real server, then also verify the live loss of the entire page.
    const account = Promise.withResolvers()
    const pause = async route => { await account.promise; await route.continue() }
    await operator.route('**/api/v1/me', pause)
    try {
      await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
      const [revoked] = await Promise.all([
        operator.waitForResponse('**/api/v1/telemetry/compare'),
        button(operator, '刷新对比').click(),
      ])
      assert.equal(revoked.status(), 403)
      await operator.getByText(/请检查所选设备的历史权限/).waitFor()
      assert.equal(await text(operator, '最大差值 0 个百分点').count(), 0)
      assert.equal(await operator.getByRole('combobox', { name: '对比设备' }).count(), 0)
      assert.equal(await operator.locator('main').getByText(/东会议室/).count(), 0)
      assert.equal(await operator.getByRole('img', { name: '同单位采样趋势' }).count(), 0)
    } finally {
      account.resolve()
    }
    await text(operator, '没有访问权限').waitFor()
    await operator.unroute('**/api/v1/me', pause)
    assert.equal(await operator.locator('main').getByText(/东会议室/).count(), 0)
    assert.deepEqual(errors, [])
    console.log(tag, 'event', notice.eventId, 'notice', notice.id)
    console.log('Sensor HTTPS, actual 35 and target 60, event-only role, expiry, threshold, retry, inbox, confirmation and 320px passed')
  }, run => run('setup-code'), tag, { devices: true })
} finally {
  await browser.close()
}
