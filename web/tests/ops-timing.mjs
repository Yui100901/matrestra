import assert from 'node:assert/strict'
import { button, choose, field, noOverflow, settledDialog, text } from './live.mjs'

export async function checkOpsTiming({ page, url, call, host }) {
  const plan = (await call('ops')).plans[0].definition
  await page.goto(url + '/console/ops?plan=' + plan.id)
  await button(page, '编辑与执行').click()
  await field(page, '方案名称').fill('更新后的手动方案')
  await button(page, '保存方案').click()
  await button(page, '查看修订 1').click()
  const version = page.getByRole('region', { name: '版本详情' })
  await text(version, '参数组 utc').waitFor()
  await noOverflow(page)
  await button(version, '以此版编辑当前方案').click()
  assert.equal(await field(page, '方案名称').inputValue(), plan.name)
  const toggle = page.getByRole('switch', { name: '启用定时计划' })
  assert.equal(await toggle.getAttribute('aria-checked'), 'false')
  await toggle.click()
  const preview = page.getByRole('group', { name: '计划时间预览' })
  const save = button(page, '保存并启用定时计划')
  async function expected(spec, input, length = 5) {
    const [r] = await Promise.all([page.waitForResponse(r => r.url().endsWith('/ops/schedule-preview') &&
      r.request().postDataJSON().cron === spec), input()])
    assert.equal(r.status(), 200)
    const { starts } = await r.json()
    assert.equal(starts.length, length)
    await preview.getByText(/下次触发/).waitFor()
    return starts
  }
  await choose(page, '计划周期', '每天')
  await expected('15 14 * * *', () => field(page, '当地执行时间').fill('14:15'))
  await choose(page, '计划周期', '每周')
  await expected('15 14 * * 4', () => choose(page, '计划星期', '星期四'))
  await choose(page, '计划周期', '固定间隔')
  const interval = await expected('@every 517s', () => field(page, '执行间隔（秒）').fill('517'))
  assert.equal(interval[1] - interval[0], 517000)
  await choose(page, '计划周期', '单次')
  assert.equal(await preview.count(), 0)
  assert.ok(await save.isDisabled())
  const once = field(page, '单次执行时间')
  await once.fill('2000-01-01T00:00')
  await page.getByText(/无法推算计划时间/).waitFor()
  assert.ok(await save.isDisabled())
  const at = new Date(Date.now() + 7 * 86400000).toISOString().slice(0, 16)
  const starts = await expected('@once ' + at, () => once.fill(at), 1)
  assert.equal(starts[0], Date.parse(at + '+08:00'))
  await noOverflow(page)
  await save.click()
  const dialog = await settledDialog(page)
  await dialog.getByText(/仅触发一次/).waitFor()
  await button(dialog, '确认执行').click()
  await button(page, '查看修订 3').waitFor()
  const current = (await call('ops')).plans[0]
  assert.equal(current.definition.name, plan.name)
  assert.equal(current.definition.cron, '@once ' + at)
  assert.equal(current.nextAt, starts[0])
  assert.equal((await host.control()).commands, 1)
  console.log('Version reuse, daily, weekly, interval and one-time previews, invalidation and schedule save passed')
}
