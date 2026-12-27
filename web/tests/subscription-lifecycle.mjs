import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, member, noOverflow, settledDialog, text } from './live.mjs'
import { registrarPoints, sensorModules, sensorSchema } from './sensor-fixture.mjs'

// A dedicated installation prevents a module restart from touching the
// alarm timer, sampling and comparison fixtures.
export async function subscriptionLifecycle(browser, tag) {
  await withHost('dist-' + tag, async (url, code) => {
    const admin = await browser.newPage(), page = await browser.newPage(), peer = await browser.newPage()
    page.setDefaultTimeout(15000)
    await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules)
    const a = await member(admin, page, url, 'first', '甲')
    const b = await member(admin, peer, url, 'second', '乙')
    const permissions = ['events.read', 'events.subscribe', 'telemetry.read', 'notices.read']
    await assign(admin, url, a.id, '灯具管理', [...registrarPoints, ...permissions])
    await assign(admin, url, b.id, '个人订阅', permissions)
    const type = await api(page, url, 'nodes/types/publish', { definition: { name: '测试灯', kind: 'device', schema: sensorSchema } })
    const lamp = await api(page, url, 'nodes/save', { change: { action: 'create', name: '主灯', typeId: type.id, version: 1, endpoints: [] } })
    const input = { nodeId: lamp.id, nodeRevision: lamp.revision, field: 'property.brightness', enabled: true, revision: 0 }
    await api(page, url, 'events/follow', input)
    await api(peer, url, 'events/follow', input)
    const removed = await api(page, url, 'events/follow', { ...input, field: 'property.temperature' })
    await api(page, url, 'events/follow', { ...removed, enabled: false })
    await page.goto(url + '/console/inbox')
    await text(page, '1 项有效订阅').waitFor()
    const row = page.locator('[data-list-row^="subscription-"]')
    await text(row, '主灯').waitFor()
    await button(row, '取消订阅').click()
    const dialog = await settledDialog(page)
    const stop = await api(admin, url, 'modules/events/preview', { enable: false })
    assert.ok(stop.token)
    await api(admin, url, 'modules/apply', { token: stop.token })
    await dialog.waitFor({ state: 'hidden' })
    await button(page, '刷新订阅').waitFor({ state: 'hidden' })
    await button(page, '刷新通知').waitFor()
    assert.equal(await text(page, '主灯').count(), 0)
    assert.equal(await text(page, '1 项有效订阅').count(), 0)
    await api(page, url, 'events/subscriptions', {}, 403)
    await enable(admin, url, 'events')
    await text(page, '0 项有效订阅').waitFor()
    await text(page, '1 项待确认').waitFor()
    await text(row, '模块停用后待恢复').waitFor()
    assert.equal(await row.count(), 1)
    await button(row, '核对恢复').click()
    await settledDialog(page)
    await text(dialog, '属性 · 亮度 · brightness').waitFor()
    await noOverflow(page)
    await button(dialog, '恢复本人订阅').click()
    await text(page, '1 项有效订阅').waitFor()
    const theirs = await api(peer, url, 'events/subscriptions', {})
    assert.equal(theirs.active, 0)
    assert.equal(theirs.pending, 1)
    // Allow the old server read to finish, then sign out while its response is delayed.
    const ready = Promise.withResolvers(), release = Promise.withResolvers(), done = Promise.withResolvers()
    await page.route('**/api/v1/events/subscriptions', async route => {
      const response = await route.fetch()
      ready.resolve()
      await release.promise
      try { await route.fulfill({ response }) } finally { done.resolve() }
    }, { times: 1 })
    await button(page, '刷新订阅').click()
    await ready.promise
    try {
      await button(page, '退出').click()
      await page.getByRole('heading', { name: '登录' }).waitFor()
      await api(page, url, 'login', { space: 'east', handle: 'second', password: b.password })
      await page.goto(url + '/console/inbox')
      await text(page, '1 项待确认').waitFor()
    } finally { release.resolve() }
    await done.promise
    assert.equal(await text(page, '1 项有效订阅').count(), 0)
    await text(page, '0 项有效订阅').waitFor()
    await page.close()
    await peer.close()
    await admin.close()
    console.log('Subscriptions: module disable and explicit owner restore, manual cancellation, account isolation passed')
  }, run => run('setup-code'), tag, { devices: true })
}
