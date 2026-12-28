import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { api, button, choose, field, text } from './live.mjs'

const { TEST_OPS_URL: url, TEST_OPS_LOGIN: password, TEST_OPS_RUN: id } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password && id)
const browser = await launch()
try {
  const page = await browser.newPage()
  page.setDefaultTimeout(15000)
  const errors = [], writes = []
  page.on('pageerror', e => errors.push(e.message))
  page.on('request', req => {
    if (/\/ops\/(preview|review|apply)$/.test(req.url())) writes.push(req.url())
  })
  await api(page, url, 'login', { space: 'east', handle: 'planner', password })
  const detail = await api(page, url, 'ops/detail', { id, revision: 0 })
  const failed = detail.results.find(x => x.status === 'failed').node
  const name = detail.targets.find(x => x.node === failed).name
  await page.addInitScript(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }))
  await page.goto(url + '/console/ops?run=' + id)
  const outcomes = page.getByRole('region', { name: '异常服务器' })
  await text(outcomes, '退出码 75 · 1 台').waitFor()
  await text(outcomes, '待核对 · 1 台').waitFor()
  await button(outcomes, '复制名单 · 退出码 75').click()
  assert.equal(await field(outcomes, '请手动复制服务器名单').inputValue(), name + '\t' + failed)
  const eligible = outcomes.getByRole('checkbox')
  assert.equal(await eligible.count(), 1)
  await eligible.check()
  await button(outcomes, '用所选 1 台新建命令').click()
  await text(page, '主机检查通过').waitFor()
  const order = page.getByRole('group', { name: '派发顺序' })
  assert.deepEqual(await order.locator('code[title]').evaluateAll(rows => rows.map(v => v.title)), [failed])
  assert.ok(await button(page, '预检执行').isDisabled())
  assert.ok(await button(page, '保存方案').isDisabled())
  assert.equal(new URL(await page.getByRole('link', { name: '查看来源任务' }).getAttribute('href'), url).searchParams.get('run'), id)
  await choose(page, '命令名称', 'uptime')
  await text(page, '主机检查通过').waitFor()
  assert.ok(await button(page, '预检执行').isEnabled())
  await button(page, '取消').click()
  await outcomes.waitFor()
  // Simulate removal of the source grant after the page has been opened.
  await page.route('**/ops/detail', route => route.fulfill({ status: 403, json: { code: 'forbidden' } }))
  await eligible.check()
  await button(outcomes, '用所选 1 台新建命令').click()
  await outcomes.getByRole('alert').waitFor()
  assert.equal(await field(page, '方案名称').count(), 0)
  await page.unroute('**/ops/detail')
  await page.goto(url + '/console/home')
  const overview = page.getByRole('region', { name: '近期运维异常与待处理' })
  await overview.getByText('异常与待处理', { exact: true }).click()
  assert.equal(await overview.getByRole('link', { name: detail.summary.name, exact: true }).count(), 1)
  await overview.getByRole('link', { name: '待处理运维' }).click()
  const row = page.getByRole('article', { name: detail.summary.name })
  await row.waitFor()
  await row.getByText('待核对', { exact: false }).waitFor()
  await row.getByRole('link', { name: '查看原任务', exact: true }).click()
  await outcomes.waitFor()
  assert.equal(new URL(page.url()).searchParams.get('run'), id)
  assert.deepEqual(writes, [])
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
