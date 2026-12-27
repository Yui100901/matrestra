import assert from 'node:assert/strict'
import { api, assign, button, choose, field, member, noOverflow, text } from './live.mjs'

export async function searchSources(browser, admin, page, other, url, saved, policy) {
  const row = name => page.getByRole('group', { name: '日志源 ' + name, exact: true })
  const activate = async source => {
    const { token } = await api(page, url, 'logs/review', { source })
    return api(page, url, 'logs/apply', { source, token })
  }
  const { id, revision, name, kind, target, selector } = (await api(page, url, 'logs')).items[0]
  await activate({ id, revision, name, kind, target, selector, enabled: true })
  const otherService = await api(page, url, 'services/apply', { policy: { ...policy, name: '内网接口' } })
  await api(page, url, 'services/probe', { id: otherService.id, revision: otherService.revision })
  const second = await activate({ name: '观察接口', kind, target: otherService.id, selector, enabled: true })
  const opens = []
  const closes = []
  page.on('request', req => {
    if (req.url().endsWith('/logs/open')) opens.push(req.postDataJSON())
    if (req.url().endsWith('/logs/close')) closes.push(req.postDataJSON().token)
  })

  await page.goto(url + '/console/logs')
  await text(row(name), '尚未采集').waitFor()
  await field(page, '查找日志源').fill('接口')
  await choose(page, '筛选采集状态', '尚未采集')
  await row(second.name).getByRole('link', { name: second.name }).click()
  await text(page, '日志源详情').waitFor()
  await button(page, '设置').waitFor()
  assert.equal(new URL(page.url()).search, '?source=' + second.id)
  assert.deepEqual(opens, [])
  await noOverflow(page)
  await button(page, '返回统一日志').click()
  await row(second.name).waitFor()
  assert.equal(await field(page, '查找日志源').inputValue(), '接口')
  assert.equal(await row(name).count(), 0)
  await button(page, '清除筛选').click()

  const term = field(page, '跨源检索关键词')
  const start = button(page, '跨源检索')
  const hits = page.getByRole('region', { name: '跨源检索结果' })
  await term.fill('文'.repeat(43))
  assert.equal(await start.isDisabled(), true)
  await term.fill('status=200')
  await start.click()
  await hits.getByText(/已检索 2 \/ 2/).waitFor()
  assert.deepEqual(opens.map(v => v.id).sort(), [id, second.id].sort())
  assert.ok(opens.every(v => v.filter === 'status=200' && v.position === 'tail'))
  assert.equal(await hits.getByText(/status=200/).count(), 3)
  assert.doesNotMatch(await hits.innerText(), /secret body|\/health/)
  assert.doesNotMatch(page.url() + await page.evaluate(() => JSON.stringify(history.state)), /status|接口/)
  await noOverflow(page)
  await page.route('**/logs/renew', r => r.fulfill({ status: 403, json: { code: 'forbidden' } }), { times: 2 })
  await hits.getByText(/无法核对读取权限/).nth(1).waitFor()
  assert.equal(await hits.getByText(/status=200/).count(), 0)
  const deadline = Date.now() + 5000
  while (new Set(closes).size < 2 && Date.now() < deadline) await new Promise(resolve => setTimeout(resolve, 20))
  assert.equal(new Set(closes).size, 2)
  // One failed provider must not discard the other provider's matches.
  await page.route('**/logs/poll', r => r.fulfill({ status: 503, json: { code: 'unavailable' } }), { times: 1 })
  await start.click()
  await hits.getByText(/暂时无法采集/).waitFor()
  await hits.getByText(/status=200/).first().waitFor()
  await button(page, '清除结果').click()
  await hits.waitFor({ state: 'detached' })
  // A delayed open still owns a real server cursor. Narrowing the list
  // must close the late token without polling it or restoring old hits.
  let release
  const gate = new Promise(resolve => { release = resolve })
  await field(page, '查找日志源').fill('接口')
  await page.route('**/logs/open', async route => {
    const response = await route.fetch()
    await gate
    await route.fulfill({ response })
  }, { times: 1 })
  await term.fill('status=200')
  const [pending] = await Promise.all([page.waitForRequest(r => r.url().endsWith('/logs/open')), start.click()])
  const late = page.waitForResponse(r => r.request() === pending)
  const token = late.then(response => response.json()).then(v => v.token)
  const released = page.waitForResponse(async r =>
    r.url().endsWith('/logs/close') && r.request().postDataJSON().token === await token)
  await field(page, '查找日志源').fill('入口')
  release()
  assert.equal((await released).status(), 200)
  assert.equal(await hits.count(), 0)
  await button(page, '清除筛选').click()
  await button(page, '刷新').click()
  await row(second.name).getByText(/最近采集/).waitFor()
  await text(row(name), '采集成功').waitFor()
  await row(second.name).getByRole('link', { name: second.name }).click()
  await button(page, '查看日志').click()
  await page.getByRole('region', { name: '脱敏记录' }).getByText(/status=200/).waitFor()
  await button(page, '关闭查看').click()
  await text(page, '日志源详情').waitFor()
  await button(page, '设置').click()
  assert.equal(await field(page, '目标标识').inputValue(), otherService.id)
  await button(page, '取消').click()

  await other.goto(url + '/console/logs?service=' + saved.id)
  await other.getByRole('link', { name }).waitFor()
  assert.equal(await text(other, second.name).count(), 0)
  assert.equal(await button(other, '跨源检索').count(), 0)
  await other.getByRole('link', { name }).click()
  await button(other, '查看日志').waitFor()
  assert.equal(await button(other, '设置').count(), 0)
  for (const query of ['source=' + id + '&source=' + second.id, 'service=' + saved.id + '&run=bad', 'source=', 'source=missing']) {
    await other.goto(url + '/console/logs?' + query)
    await other.getByText(/未找到可见日志源/).waitFor()
    assert.equal(await button(other, '查看日志').count(), 0)
  }
  const limited = await browser.newPage()
  try {
    const user = await member(admin, limited, url, 'onlylogs')
    await assign(admin, url, user.id, '日志入口', ['logs.read'])
    await limited.goto(url + '/console/logs?source=' + id)
    await limited.getByText(/未找到可见日志源/).waitFor()
    assert.equal(await text(limited, name).count(), 0)
    assert.equal(await text(limited, '采集成功').count(), 0)
    assert.equal(await button(limited, '查看日志').count(), 0)
  } finally { await limited.close() }
  console.log('Authorized source detail, cross-source reads, revocation, partial failure and read-only navigation passed')
}
