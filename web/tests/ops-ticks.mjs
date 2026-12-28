import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { api, button, text } from './live.mjs'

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
  await page.goto(url + '/console/ops?view=targets')
  const rule = (await api(page, url, 'ops')).savedTargets[0]
  if (phase === 'visible') {
    await text(page, '与上次确认相比 · 新增 1 台 · 移除 1 台').waitFor()
    const link = page.getByRole('link', { name: '批量命令' })
    const target = new URL(await link.getAttribute('href'), url)
    assert.equal(target.searchParams.get('saved'), rule.id)
    assert.ok(!target.searchParams.has('nodes'))
    await link.click()
    await text(page, '主机检查通过').waitFor()
    const [preview] = await Promise.all([page.waitForResponse('**/ops/preview'), button(page, '预检执行').click()])
    assert.equal(preview.status(), 200)
    assert.deepEqual(preview.request().postDataJSON().savedTarget, { id: rule.id, revision: rule.revision })
    assert.deepEqual((await api(page, url, 'ops')).savedTargets[0].confirmed, rule.confirmed)
  } else {
    await text(page, '上次确认的名单已无法完整核验，请核对当前目标。').waitFor()
    assert.equal(rule.confirmed, undefined)
    assert.equal(rule.confirmedAt, undefined)
  }
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
