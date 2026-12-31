import assert from 'node:assert/strict'
import { api, button, choose, field, noOverflow, text } from './live.mjs'
import { auditLinks } from './audit-links.mjs'

const stages = [
  ['batches.reserve', '群控目标已预留', '目标预留', 3],
  ['batches.target.queued', '群控单台动作已排队', '单台排队', 3],
  ['batches.release', '群控批次已放行', '批次放行', 2],
  ['batches.target.succeeded', '群控单台动作成功', '单台成功', 3],
  ['batches.pause.between', '群控批间暂停', '批间暂停', 1],
]

export async function batchAudit(page, audit, url, cause, items, side) {
  const read = async (actor, query, field = 'action') =>
    (await api(actor, url, 'iam/audit/search', { query, field })).items
  const trace = await read(page, cause, 'cause')
  const actions = trace.map(row => row.action)
  assert.equal(actions[0], 'batches.accept')
  assert.equal(actions.at(-1), 'batches.finished.success')
  // The worker can additionally observe an in-flight delivery between pull and receipt.
  assert.equal(actions.filter(v => !['batches.target.sent', 'batches.target.received'].includes(v)).length, 15)
  assert.ok(actions.indexOf('batches.pause.between') < actions.indexOf('batches.continue'))
  assert.ok(trace.every(v => v.cause === cause))
  await page.goto(url + '/console/audit?cause=' + cause)
  const rows = page.getByRole('article')
  await rows.last().waitFor()
  assert.deepEqual(await rows.evaluateAll(els => els.map(el => el.getAttribute('aria-label'))), actions)
  for (const [action, label, term, count] of stages) {
    const targets = trace.filter(row => row.action === action).map(row => row.target)
    assert.equal(targets.length, count)
    if (count === 3) assert.deepEqual(targets.sort(), items.map(v => action === 'batches.reserve' ? v.nodeId : v.operationId).sort())
    const group = page.getByRole('article', { name: action, exact: true })
    assert.deepEqual(await group.locator('strong').allTextContents().then(v => v.map(s => s.trim())), Array(count).fill(label))
    const original = await read(page, action)
    for (const query of [term, label]) assert.deepEqual(await read(page, query), original)
  }
  assert.equal(await rows.locator('strong').count(), actions.length)
  const hidden = await read(audit, '目标预留')
  assert.equal(hidden.filter(row => row.cause === cause).length, 3)
  assert.ok(hidden.every(row => !row.targetName))
  assert.deepEqual(await read(audit, '前排灯', 'target'), [])
  await noOverflow(page)
  const link = await auditLinks(page, url, cause, trace)
  await audit.goto(link)
  await audit.getByRole('article', { name: 'batches.finished.success' }).waitFor()
  assert.equal(await audit.getByRole('article').count(), trace.length)
  assert.doesNotMatch(await audit.locator('main').innerText(), /前排灯|后排灯|侧灯/)
  await auditEmpty(audit, url, cause)

  // Push the reservation to page two with real, authenticated device exchanges.
  for (let n = 0; n < 100; n++) assert.deepEqual(await side.call('action', { mode: 'pull' }), {})
  await button(page, '全部').click()
  const more = button(page, '更多筛选')
  if (await more.isVisible()) await more.click()
  await choose(page, '查找范围', '仅目标')
  await field(page, '查找记录').fill('侧灯')
  await text(page, '第 1 页 · 本页 20 条').waitFor()
  await choose(page, '审计每页条数', '每页 100 条')
  await text(page, '第 1 页 · 本页 100 条').waitFor()
  await button(page, '更早记录').click()
  const row = page.getByRole('article', { name: 'batches.reserve' }).filter({ hasText: cause })
  await row.locator('summary').click()
  await button(row, '查看全过程').click()
  await button(page, '复制全过程链接').waitFor()
  assert.equal(page.url(), link)
  assert.deepEqual(Object.keys(await page.evaluate(() => history.state)), ['visit'])
  await page.goBack()
  await page.getByText(/^第 2 页 · 本页/).waitFor()
  assert.equal(await field(page, '查找记录').inputValue(), '侧灯')
  assert.equal(await row.evaluate(el => el === document.activeElement), true)
  assert.equal(page.url(), url + '/console/audit')
}

async function auditEmpty(page, url, cause) {
  const find = field(page, '查找记录')
  const empty = page.getByText(/名称只匹配当前有权读取的节点和成员/)
  const rows = page.getByRole('article')
  await button(page, '清除筛选').click()
  await rows.first().waitFor()
  let message
  for (const name of ['前排灯', '从未登记的灯']) {
    const done = page.waitForResponse(r => r.url().endsWith('/iam/audit/search') && r.request().postDataJSON().query === name)
    await find.fill(name)
    assert.equal((await done).status(), 200)
    await empty.waitFor()
    assert.equal(await rows.count(), 0)
    const visible = await page.locator('main').innerText()
    if (message) assert.equal(visible, message)
    message = visible
    await noOverflow(page)
  }
  await page.getByRole('link', { name: '查看我的权限' }).press('Enter')
  await page.waitForURL(url + '/console/capabilities')
  await button(page, '返回空间审计').click()
  await empty.waitFor()
  assert.equal(await find.inputValue(), '从未登记的灯')
  await button(page, '按操作号或群控号查找').press('Enter')
  await text(page, '请填写完整的业务关联号').waitFor()
  assert.ok(await find.evaluate(el => el === document.activeElement))
  await page.route('**/api/v1/iam/audit/search', route => route.abort('connectionreset'), { times: 1 })
  await find.fill(cause)
  await button(page, '重试').waitFor()
  assert.equal(await empty.count(), 0)
  await button(page, '重试').click()
  await page.getByRole('article', { name: 'batches.accept' }).waitFor()
  assert.equal(page.url(), url + '/console/audit')
  await page.goto(url + '/console/audit?cause=not-found')
  await empty.waitFor()
  assert.equal(await button(page, '复制全过程链接').count(), 0)
}
