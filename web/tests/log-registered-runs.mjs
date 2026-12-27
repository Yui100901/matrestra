import assert from 'node:assert/strict'
import { api, button, field, identifier, noOverflow, text, verifyCopy } from './live.mjs'

export async function registeredRuns(page, url, selected, recent, additional, checkRun) {
  const source = name => page.getByRole('group', { name: '日志源 ' + name, exact: true })
  const summary = name => source(name).getByRole('group', { name: '目标运行' })
  const link = name => source(name).getByRole('link', { name: '查看原运行' })
  const keyword = field(page, '查找日志源')
  const pattern = '**/api/v1/engine/tasks'
  const batch = () => page.waitForResponse(r => r.url().endsWith('/engine/tasks') && !!r.request().postDataJSON().runIds)
  const requests = []
  const collect = r => {
    if (r.url().endsWith('/engine/tasks')) requests.push(r.postDataJSON())
  }
  const add = (name, target) => api(page, url, 'logs/apply', { source: { name, kind: 'task', target } })
  await checkRun(summary('运行采集'), selected)
  await add('另一次运行', recent.id)
  page.on('request', collect)
  const [response] = await Promise.all([batch(), page.reload()])
  assert.deepEqual(response.request().postDataJSON().runIds.sort(), [selected.id, recent.id].sort())
  for (const [name, run] of [['运行采集', selected], ['另一次运行', recent]]) {
    await checkRun(summary(name), run)
    await verifyCopy(page, '复制运行编号', run.id, summary(name))
    const [original] = await Promise.all([page.waitForEvent('popup'), link(name).click()])
    try {
      await text(original, '运行结果 · 成功').waitFor()
      assert.equal(new URL(original.url()).searchParams.get('graph'), run.object)
      assert.equal(new URL(original.url()).searchParams.get('run'), run.id)
      await identifier(original, run.id).first().waitFor()
      await original.getByRole('link', { name: '查看运行日志' }).click()
      await original.getByRole('group', { name: '日志源 ' + name, exact: true }).waitFor()
      assert.equal(new URL(original.url()).searchParams.get('run'), run.id)
      assert.equal(await original.getByRole('group', { name: /^日志源 / }).count(), 1)
      await original.goBack()
      await text(original, '运行结果 · 成功').waitFor()
      await identifier(original, run.id).first().waitFor()
    } finally { await original.close() }
  }
  await noOverflow(page)

  await keyword.fill('运行采集')
  await checkRun(summary('运行采集'), selected)
  assert.equal(await source('另一次运行').count(), 0)
  // A delayed response for a previous list cannot replace the new row.
  let release
  const blocked = new Promise(resolve => { release = resolve })
  const late = batch()
  await page.route(pattern, async route => {
    const res = await route.fetch()
    await blocked
    await route.fulfill({ response: res })
  }, { times: 1 })
  const switching = page.waitForRequest(r => r.url().endsWith('/engine/tasks') && r.postDataJSON().runIds?.includes(recent.id))
  await keyword.fill('另一次运行')
  await switching
  await keyword.fill('运行采集')
  await checkRun(summary('运行采集'), selected)
  release()
  await late
  assert.equal(await source('另一次运行').count(), 0)
  assert.equal(await identifier(page, recent.id).count(), 0)

  for (const [status, message] of [[200, /未找到可见运行/], [503, /运行摘要读取失败/], [403, /当前账号无权查询执行图任务/]]) {
    await page.route(pattern, r => r.fulfill({ status, json: status === 200 ? { items: [recent], more: false } : { code: 'unavailable' } }), { times: 1 })
    await button(page, '刷新').click()
    await source('运行采集').getByText(message).waitFor()
    assert.equal(await link('运行采集').count(), 0)
    assert.equal(await summary('运行采集').count(), 0)
    assert.ok(await button(source('运行采集'), '查看日志').isEnabled())
    assert.equal(await keyword.inputValue(), '运行采集')
  }
  await page.route(pattern, r => r.fulfill({ json: { items: [{ ...selected, state: 'running', status: 'running' }], more: false } }), { times: 1 })
  await button(page, '刷新').click()
  await summary('运行采集').getByText(/执行中/).waitFor()
  await summary('运行采集').getByText(/成功/).waitFor()
  await checkRun(summary('运行采集'), selected)
  for (const [i, item] of additional.entries()) await add('分页' + i, item.id)
  requests.length = 0
  await page.reload()
  await page.getByText(/显示 1–10，共 12 个来源/).waitFor()
  await page.getByRole('link', { name: '查看原运行' }).nth(9).waitFor()
  await button(page, '下一页来源').click()
  await page.getByText(/显示 11–12，共 12 个来源/).waitFor()
  await page.getByRole('link', { name: '查看原运行' }).nth(1).waitFor()
  assert.deepEqual(requests.map(q => q.runIds.length), [10, 2])
  assert.equal(new Set(requests.flatMap(q => q.runIds)).size, 12)
  await keyword.fill(selected.id)
  await checkRun(summary('运行采集'), selected)
  assert.equal(await button(page, '下一页来源').count(), 0)
  assert.ok(!page.url().includes(selected.id))
  await noOverflow(page)
  page.off('request', collect)
  console.log('Saved log sources show exact scoped runs, retain filters, discard stale batches and refresh active runs')
}
