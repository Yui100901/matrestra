import assert from 'node:assert/strict'
import { api, assign, box, button, check, choose, member, noOverflow, text } from './live.mjs'

const link = (page, name) => page.getByRole('link', { name, exact: true })

export async function subscriptionStart(browser, admin, url, nodes) {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } })
  const page = await context.newPage()
  const calls = [], errors = []
  context.setDefaultTimeout(12000)
  context.on('page', tab => tab.on('pageerror', e => errors.push(e.name)))
  page.on('pageerror', e => errors.push(e.name))
  context.on('request', r => {
    const path = new URL(r.url()).pathname
    if (/\/(events\/(follow|board)|telemetry\/(fields|compare))$/.test(path)) calls.push([path, r.postDataJSON()])
  })
  const user = await member(admin, page, url, 'subscriber', '仅设备订阅')
  await assign(admin, url, user.id, '观测和消息', ['telemetry.read', 'telemetry.history', 'events.read', 'notices.read'])
  const role = await api(admin, url, 'iam/roles', { name: '允许订阅', permissions: ['events.read', 'events.subscribe'] })
  const sub = await api(admin, url, 'iam/bindings', {
    memberId: user.id, roleId: role.id, roleRevision: role.revision,
    scopes: nodes.slice(0, 2).map(n => ({ project: 'inventory', environment: 'device', node: n.id, object: n.id })),
  })
  const [first, second] = nodes
  const nav = page.getByRole('navigation', { name: '功能导航' })
  const start = link(page, '去订阅字段')
  const entry = url + '/console/telemetry?panel=feed&subscribe=1'
  await page.goto(url + '/console/telemetry?node=' + first.id)
  await button(page, '实际与期望').waitFor()
  await button(page, '多设备对比').click()
  for (const n of nodes.slice(1)) {
    await choose(page, '对比设备', n.name + ' · ' + n.id)
    await box(page, '对比设备').press('Escape')
  }
  await text(page, '已选 3 台').waitFor()
  await link(nav, '通知与告警').click()
  await check(page, '仅看未读').uncheck()
  await check(page, '仅看告警与恢复').uncheck()
  await start.waitFor()
  calls.length = 0
  await start.click()
  await button(page, '订阅此字段').waitFor()
  assert.equal(await button(page, '告警与订阅').getAttribute('aria-pressed'), 'true')
  assert.equal(await box(page, '对比设备').count(), 0)
  assert.deepEqual(calls, [['/api/v1/events/board', { id: first.id }]])
  await noOverflow(page)
  await button(page, '返回通知与告警').click()
  await start.waitFor()
  for (const label of ['仅看未读', '仅看告警与恢复']) assert.equal(await check(page, label).isChecked(), false)

  // Normal observation must still restore the existing comparison.
  await link(page, '前往设备观测').click()
  await text(page, '已选 3 台').waitFor()
  await box(page, '对比属性 3').waitFor()
  await page.goBack()
  await start.waitFor()
  const fresh = await context.newPage()
  await fresh.setViewportSize({ width: 390, height: 844 })
  await fresh.goto(entry)
  await text(fresh, '请选择要订阅的设备。').waitFor()
  assert.equal(await button(fresh, '订阅此字段').count(), 0)
  calls.length = 0
  await choose(fresh, '观测节点', second.name + ' · ' + second.id)
  await button(fresh, '订阅此字段').waitFor()
  assert.equal(new URL(fresh.url()).searchParams.get('node'), second.id)
  await fresh.reload()
  await button(fresh, '订阅此字段').waitFor()
  assert.equal(await button(fresh, '告警与订阅').getAttribute('aria-pressed'), 'true')
  await noOverflow(fresh)
  assert.deepEqual(calls, Array(2).fill(['/api/v1/events/board', { id: second.id }]))
  await fresh.goto(url + '/console/telemetry?panel=feed&node=' + second.id + '&field=property.unknown')
  await text(fresh, '原告警字段不可用，请重新选择。').waitFor()
  assert.equal(await button(fresh, '订阅此字段').count(), 0)
  await box(fresh, '订阅字段').waitFor()
  assert.equal(calls.some(([path]) => path.endsWith('/follow')), false)
  await fresh.close()
  assert.deepEqual((await api(page, url, 'events/board', { id: second.id })).follows, [])

  calls.length = 0
  // This device can be compared and read, but is outside the subscription grant.
  await page.goto(entry + '&node=' + nodes[2].id)
  await text(page, '原节点不可用或无订阅权限，请重新选择').waitFor()
  await page.goto(entry + '&node=unknown')
  await text(page, '原节点不可用或无订阅权限，请重新选择').waitFor()
  await page.goto(entry + '&node=' + first.id + '&node=' + second.id)
  await text(page, '原节点不可用或无订阅权限，请重新选择').waitFor()
  assert.deepEqual(calls, [])
  await api(admin, url, 'iam/bindings/revoke', { id: sub.id, revision: sub.revision })
  await page.goto(entry + '&node=' + first.id)
  await page.getByText(/暂无可订阅的设备/).waitFor()
  assert.equal(await box(page, '订阅字段').count(), 0)
  assert.deepEqual(calls, [])
  await page.goto(url + '/console/inbox')
  await page.getByText(/查看订阅告警需要/).waitFor()
  assert.equal(await start.count(), 0)
  assert.deepEqual(errors, [])
  await context.close()
  console.log('Single-device subscription entry, comparison memory, inbox filters, fresh tab and revoked rights passed')
}
