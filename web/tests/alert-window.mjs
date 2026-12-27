import assert from 'node:assert/strict'
import { api, assign, button, choose, field, member, noOverflow, settledDialog, text } from './live.mjs'
import { validateWindow } from '../src/features/telemetry/windowRules.ts'

const valid = (limits, above, below, seconds) => validateWindow({ unit: '', ...limits }, { above, below, seconds }).valid
assert.ok(valid({}, '-1', '-20.5', '86400'))
assert.ok(valid({ minimum: -10 }, '1e3', '-9.9', '1'))
assert.ok(valid({ maximum: 0 }, '-1', '-3', '60'))
assert.ok(!valid({ maximum: 0 }, '0', '-1', '60'))
assert.ok(!valid({ minimum: -10 }, '0', '-10', '60'))
for (const value of ['', ' ', 'NaN', '1e999', '0x20']) assert.ok(!valid({}, value, '-1', '1'))
for (const seconds of ['', '1.1', '0', '86401']) assert.ok(!valid({}, '30', '29', seconds))

// Separate nodes, grants and windows from the live alarm/timer and module
// lifecycle fixtures. The editor needs property read, not history access.
export async function checkWindows(browser, admin, url) {
  const page = await browser.newPage({ viewport: { width: 320, height: 860 } })
  page.setDefaultTimeout(12000)
  const writer = await member(admin, page, url, 'window-author', '告警配置员')
  await assign(admin, url, writer.id, '设置窗口', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read',
    'telemetry.read', 'events.read', 'events.manage'])
  const device = async (name, properties) => {
    const type = await api(page, url, 'nodes/types/publish', { definition: { name, kind: 'device',
      schema: { properties, actions: [], events: [] } } })
    return api(page, url, 'nodes/save', { change: { action: 'create', name, typeId: type.id, version: 1, endpoints: [] } })
  }
  const lamp = await device('亮度测试灯', [{ key: 'brightness', type: 'integer', unit: '%', minimum: 0, maximum: 100 }])
  const sensor = await device('量程探头', [
    { key: 'brightness', type: 'number', unit: 'lx', minimum: -20 },
    { key: 'temperature', type: 'number', unit: '℃', maximum: 0 },
    { key: 'pressure', type: 'number', unit: 'Pa' },
  ])
  const writes = []
  page.on('request', r => { if (r.url().endsWith('/events/window')) writes.push(r.postDataJSON()) })
  const open = async hint => {
    await button(page, '设置告警窗口').click()
    const dialog = await settledDialog(page)
    await text(dialog, hint).waitFor()
    return dialog
  }
  await page.goto(url + '/console/telemetry?panel=feed&node=' + lamp.id)
  const dialog = await open('0% < 下界 < 上界 < 100%')
  await dialog.getByText(/告警窗口 · 亮度 · brightness/).waitFor()
  const save = button(dialog, '保存窗口')
  const above = field(dialog, '上界'), below = field(dialog, '下界'), seconds = field(dialog, '持续秒数')
  const invalid = async (input, value, hint) => {
    await input.fill(value)
    await dialog.getByText(hint).waitFor()
    assert.equal(await input.getAttribute('aria-invalid'), 'true')
    assert.ok(await save.isDisabled())
    await input.press('Enter')
    await save.click({ force: true })
    await noOverflow(page)
    assert.equal(writes.length, 0)
  }
  await below.fill('60')
  await invalid(above, '100', /上界须小于 100%/)
  await above.fill('80')
  await invalid(below, '0', /下界须大于 0%/)
  await invalid(below, '80', /下界须小于 80%/)
  await invalid(below, '', /请填写有效的下界/)
  await below.fill('70')
  await invalid(above, '', /请填写有效的上界/)
  await above.fill('90')
  for (const n of ['', '0', '1.5', '86401']) await invalid(seconds, n, /请输入 1–86400 之间的整数秒数/)
  for (const n of ['1', '86400', '60']) {
    await seconds.fill(n)
    assert.ok(await save.isEnabled())
  }
  const policy = { nodeId: lamp.id, nodeRevision: lamp.revision, revision: 0, key: 'brightness',
    above: 90, below: 70, seconds: 60, enabled: true }
  for (const change of [{ above: 100 }, { below: 0 }, { below: 90 }, { seconds: 86401 }]) {
    await api(page, url, 'events/window', { ...policy, ...change }, 400)
  }
  await save.click()
  await dialog.waitFor({ state: 'hidden' })
  assert.deepEqual(writes, [policy])
  const board = () => api(page, url, 'events/board', { id: lamp.id })
  assert.deepEqual((await board()).windows[0].policy, { ...policy, revision: 1 })
  await open('0% < 下界 < 上界 < 100%')
  await above.fill('95')
  await api(page, url, 'events/window', { ...policy, revision: 1, above: 85 })
  await save.click()
  await dialog.getByText(/现有上界 85/).waitFor()
  assert.equal(await above.inputValue(), '95')
  assert.ok(await save.isDisabled())
  await button(dialog, '取消').click()
  assert.equal((await board()).windows[0].policy.above, 85)
  await page.setViewportSize({ width: 1440, height: 900 })
  await choose(page, '观测节点', sensor.name + ' · ' + sensor.id)
  await open('-20lx < 下界 < 上界')
  assert.doesNotMatch(await dialog.innerText(), /100%/)
  await below.fill('-20')
  await dialog.getByText(/下界须大于 -20lx/).waitFor()
  await button(dialog, '取消').click()
  await choose(page, '订阅字段', 'property.temperature')
  await open('下界 < 上界 < 0℃')
  await above.fill('-5.5')
  await below.fill('-10')
  assert.ok(await save.isEnabled())
  await button(dialog, '取消').click()
  await choose(page, '订阅字段', 'property.pressure')
  await open('下界 < 上界')
  assert.doesNotMatch(await dialog.innerText(), /℃|lx|100%/)
  await noOverflow(page)
  await seconds.press('Enter')
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(writes.at(-1).nodeId, sensor.id)
  assert.equal(writes.at(-1).key, 'pressure')
  await page.close()
  console.log('Alert units, strict boundaries, empty inputs, duration, 409, device change and server rejection passed')
}
