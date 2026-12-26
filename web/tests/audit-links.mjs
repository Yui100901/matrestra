import assert from 'node:assert/strict'
import { box, button, choose, field, noOverflow, text } from './live.mjs'

const audit = '/console/audit'
const search = '/api/v1/iam/audit/search'

export async function auditLinks(page, url, cause, trace) {
  const rows = page.getByRole('article')
  const linked = url + audit + '?cause=' + cause
  const find = field(page, '查找记录')
  const original = trace.map(row => row.action)
  async function checkTrace() {
    await text(page, '第 1 页 · 本页 ' + original.length + ' 条').waitFor()
    assert.equal(page.url(), linked)
    assert.equal(await find.inputValue(), cause)
    assert.deepEqual(await rows.evaluateAll(list => list.map(row => row.getAttribute('aria-label'))), original)
    await noOverflow(page)
  }

  // The first row is the most recent, not necessarily the acceptance event.
  await page.goto(url + audit)
  assert.equal(await button(page, '人员操作').getAttribute('aria-pressed'), 'true')
  await button(page, '全部').click()
  const more = button(page, '更多筛选')
  if (await more.isVisible()) await more.click()
  await choose(page, '执行结果', '成功')
  const outcome = page.locator('.ant-select').filter({ has: box(page, '执行结果'), hasText: '成功' })
  await outcome.waitFor({ state: 'visible' })
  await find.fill(cause)
  await rows.filter({ hasText: cause }).first().waitFor()
  await text(page, '第 1 页 · 本页 ' + trace.length + ' 条').waitFor()
  const selected = rows.nth(2)
  await selected.locator('summary').click()
  const entry = button(selected, '查看全过程')
  await entry.focus()
  const target = await selected.getAttribute('data-list-row')
  await entry.press('Enter')
  await button(page, '复制全过程链接').waitFor()
  await checkTrace()
  const viewport = page.viewportSize()
  await page.setViewportSize({ width: 1440, height: 900 })
  const copy = await button(page, '复制全过程链接').boundingBox()
  const reset = await button(page, '清除筛选').boundingBox()
  assert.ok(Math.abs(copy.y - reset.y) < 2)
  await page.setViewportSize(viewport)
  // Keep synthetic links off the developer's clipboard. CI exercises Chromium's native API.
  if (process.env.GITHUB_ACTIONS) await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], { origin: url })
  else await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', {
    configurable: true, value: { writeText: v => { window.copied = v } },
  }))
  await button(page, '复制全过程链接').click()
  await text(page, '已复制全过程链接').waitFor()
  const link = await page.evaluate(() => navigator.clipboard.readText?.() ?? window.copied)
  if (!process.env.GITHUB_ACTIONS) await page.evaluate(() => { delete navigator.clipboard; delete window.copied })
  assert.equal(link, linked)
  await button(page, '返回空间审计').click()
  await page.waitForFunction(id => document.activeElement?.dataset.listRow === id, target)
  assert.ok(target)
  assert.equal(page.url(), url + audit)
  assert.equal(await find.inputValue(), cause)
  assert.equal(await button(page, '全部').getAttribute('aria-pressed'), 'true')
  await outcome.waitFor({ state: 'visible' })
  assert.equal(await outcome.count(), 1)
  await page.goForward()
  await checkTrace()
  await page.reload()
  await checkTrace()
  await button(page, '清除筛选').click()
  assert.equal(page.url(), url + audit)
  await page.reload()
  await rows.first().waitFor()
  assert.equal(await find.inputValue(), '')
  await page.goto(link)
  await checkTrace()
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }))
  await button(page, '复制全过程链接').click()
  const manual = field(page, '请手动复制全过程链接')
  assert.equal(await manual.inputValue(), linked)
  await noOverflow(page)

  const queries = []
  const collect = r => { if (r.url().endsWith(search)) queries.push(r.postDataJSON()) }
  page.on('request', collect)
  for (const value of ['', 'bad%20link', cause + '&cause=' + cause, cause + '?cause=again']) {
    await page.goto(url + audit + '?cause=' + value)
    await text(page, '关联链接无效，请清除筛选后重新查询').waitFor()
    assert.equal(await rows.count(), 0)
    assert.equal(await button(page, '复制全过程链接').count(), 0)
  }
  page.off('request', collect)
  assert.deepEqual(queries, [])
  await button(page, '清除筛选').click()
  await rows.first().waitFor()
  assert.equal(page.url(), url + audit)
  console.log('Exact audit link, history, clipboard, reload and invalid inputs passed for', trace.length, 'events')
  return link
}
