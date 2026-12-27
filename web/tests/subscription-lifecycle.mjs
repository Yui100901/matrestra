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
    await assign(admin, url, a.id, '灯具管理', [...registrarPoints, 'nodes.manage', ...permissions])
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

    // A rename changes the device revision for both the active subscription
    // and the one still waiting after the module restart.
    const editor = await browser.newPage()
    await api(editor, url, 'login', { space: 'east', handle: 'first', password: a.password })
    const revised = await api(editor, url, 'nodes/save', { change: { action: 'update', id: lamp.id, name: '改名主灯',
      typeId: lamp.typeId, version: lamp.version, revision: lamp.revision } })
    for (const actor of [editor, peer]) {
      const list = await api(actor, url, 'events/subscriptions', {})
      assert.equal(list.active, 0)
      assert.equal(list.pending, 1)
      assert.equal(list.items[0].state, 'changed')
      assert.equal(list.items[0].previousNodeRevision, lamp.revision)
      assert.equal(list.items[0].follow.nodeRevision, revised.revision)
    }
    await page.setViewportSize({ width: 320, height: 840 })
    await button(page, '刷新订阅').click()
    await text(row, '设备修订已从 ' + lamp.revision + ' 变为 ' + revised.revision + '，请重新核对字段。').waitFor()
    assert.equal(await button(row, '核对恢复').count(), 0)
    await button(row, '取消订阅').waitFor()
    await noOverflow(page)
    await row.getByRole('link', { name: '查看当前字段', exact: true }).click()
    await button(page, '订阅此字段').waitFor()
    const target = new URL(page.url()).searchParams
    assert.equal(target.get('node'), lamp.id)
    assert.equal(target.get('field'), input.field)
    assert.equal((await api(peer, url, 'events/subscriptions', {})).active, 0)
    const update = page.waitForResponse('**/api/v1/events/follow')
    await button(page, '订阅此字段').click()
    const response = await update
    assert.equal(response.status(), 200)
    assert.deepEqual(response.request().postDataJSON(), { ...theirs.items[0].follow, enabled: true, nodeRevision: revised.revision })
    assert.equal((await api(peer, url, 'events/subscriptions', {})).active, 1)
    assert.deepEqual((await api(peer, url, 'events/recovery', {})).items, [])
    assert.equal((await api(editor, url, 'events/subscriptions', {})).active, 0)
    await noOverflow(page)
    await editor.close()
    await page.close()
    await peer.close()
    await admin.close()
    console.log('Subscriptions: module disable and explicit owner restore, manual cancellation, account isolation and changed revision passed')
  }, run => run('setup-code'), tag, { devices: true })
}
