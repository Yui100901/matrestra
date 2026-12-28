import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { api, text } from './live.mjs'

const { TEST_OPS_URL: url, TEST_OPS_LOGIN: password, TEST_OPS_RUN: run, TEST_OPS_PLAN: id, TEST_OPS_PHASE: phase } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password && run && id)
const browser = await launch()
try {
  const page = await browser.newPage()
  page.setDefaultTimeout(13000)
  const errors = []
  page.on('pageerror', e => errors.push(e.message))
  await api(page, url, 'login', { space: 'east', handle: 'planner', password })
  const [response] = await Promise.all([
    page.waitForResponse('**/ops/plan-ticks'),
    page.goto(url + '/console/ops?plan=' + id),
  ])
  await text(page, '换版后的方案').first().waitFor()
  const { items } = await response.json()
  if (phase === 'visible') {
    assert.equal(items.length, 2)
    assert.equal(items[0].runId, run)
    await text(page, '已超出触发窗口，按漏跑策略跳过。').waitFor()
    const link = page.getByRole('link', { name: '查看运行', exact: true })
    assert.equal(new URL(await link.getAttribute('href'), url).searchParams.get('run'), run)
  } else {
    assert.equal(phase, 'restricted')
    assert.deepEqual(items, [])
    await text(page, '定时计划触发后，会在此记录执行时间和漏跑处理结果。').waitFor()
    assert.equal(await page.getByText(/旧范围定时方案/).count(), 0)
    const [detail] = await Promise.all([
      page.waitForResponse('**/ops/detail'),
      page.goto(url + '/console/ops?run=' + run),
    ])
    assert.equal(detail.status(), 403)
    assert.ok(!(await detail.text()).includes('旧范围定时方案'))
    assert.equal(await page.getByText(/旧范围定时方案/).count(), 0)
  }
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
