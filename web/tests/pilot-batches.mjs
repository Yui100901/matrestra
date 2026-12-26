// The Go test supplies the loopback management endpoint and two real
// batch IDs from the mixed-channel run. No mocked responses or user data.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { launch } from './runtime.mjs'
import { api, button, choose, noOverflow, text } from './live.mjs'

const { url, password, normal, fault, checked } = JSON.parse(readFileSync(0, 'utf8'))
assert.equal(new URL(url).hostname, '127.0.0.1')
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 390, height: 860 } })
  page.setDefaultTimeout(12000)
  const errors = []
  page.on('pageerror', e => errors.push(e.name))
  await api(page, url, 'login', { space: 'east', handle: 'pilot', password })
  if (checked) await afterReview(page)
  else await beforeReview(page)
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}

async function afterReview(page) {
  await page.goto(url + '/console/tasks')
  await button(page.getByRole('group', { name: '任务状态' }), '完成').click()
  const task = page.getByRole('article').filter({ hasText: '已人工核对' })
  await task.getByRole('link', { name: '查看原任务' }).click()
  await page.waitForURL(u => u.searchParams.get('batch') === fault)
  const detail = page.getByRole('region', { name: '群控详情' })
  await text(detail, '已核对 2 台 · 待核对 0 台').waitFor()
  for (const finding of ['人工确认已执行', '人工确认未执行', '迟到回执 · 执行成功']) {
    await text(detail, finding).waitFor()
  }
  assert.equal(await text(detail, '原结果未知').count(), 2)
  assert.equal(await text(detail, '待核对').count(), 0)
  await noOverflow(page)
  console.log('completed parent links back to both manual findings, original unknowns and late receipt')
}

async function beforeReview(page) {
  const { items } = await api(page, url, 'batches/get', { id: normal })
  const nodes = ['https', 'wss', 'mqtt'].map(c => items.find(v => v.channel === c))
  assert.ok(nodes.every(v => v && v.confirmedAt > v.finishedAt && v.readingId))

  await page.goto(url + '/console/batches?batch=' + normal)
  const records = page.getByRole('list', { name: '群控批次' })
  await records.getByRole('listitem').nth(1).waitFor()
  assert.equal(await records.getByRole('listitem').count(), 2)
  const detail = page.getByRole('region', { name: '群控详情' })
  const row = node => detail.getByRole('article', { name: node.nodeName, exact: true })
  for (const node of nodes) {
    const target = row(node)
    await text(target, '回报已确认').waitFor()
    await target.getByText(new RegExp(node.channel.toUpperCase() + ' · 代次')).waitFor()
    await target.locator('summary').click()
    await text(target, node.readingId).waitFor()
    const stamp = await target.locator('dt').filter({ hasText: '可信属性确认' }).locator('+ dd').innerText()
    assert.ok(stamp.endsWith('.' + String(node.confirmedAt % 1000).padStart(3, '0')))
  }
  await noOverflow(page)
  await records.getByRole('button').filter({ has: page.locator('[title="' + fault + '"]') }).click()
  await text(row(nodes[0]), '迟到回执 · 执行成功').waitFor()
  await row(nodes[0]).locator('summary').click()
  const late = await row(nodes[0]).locator('dt').filter({ hasText: '迟到回执时间' }).locator('+ dd').innerText()
  assert.notEqual(late, '—')
  for (const node of nodes.slice(0, 2)) await text(row(node), '待核对').waitFor()
  assert.equal(await row(nodes[1]).getByText(/迟到回执 ·/).count(), 0)
  assert.equal(await detail.getByText(/重新预检失败项/).count(), 0)
  await noOverflow(page)
  console.log('two historical batches, three confirmations, two unknowns and one late receipt')

  await page.goto(url + '/console/inbox')
  const notices = page.getByRole('link', { name: '查看节点通知' })
  const alerts = page.getByRole('link', { name: '查看节点告警' })
  for (const links of [notices, alerts]) {
    await links.nth(2).waitFor()
    const ids = await links.evaluateAll(rows => rows.map(r => new URL(r.href).searchParams.get('node')))
    assert.deepEqual(ids.sort(), nodes.map(v => v.nodeId).sort())
  }
  await noOverflow(page)
  const [refreshed] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/notices/list')),
    button(page, '标为已读').first().click(),
  ])
  assert.equal((await refreshed.json()).items.length, 2)
  await notices.nth(2).waitFor({ state: 'detached' })
  await notices.nth(1).waitFor()
  assert.equal(await notices.count(), 2)
  assert.equal(await alerts.count(), 3)
  console.log('three alert links and three personal notifications, independently acknowledged')

  await page.goto(url + '/console/telemetry?node=' + nodes[0].nodeId)
  await button(page, '多设备对比').click()
  const peers = page.getByRole('combobox', { name: '对比设备' })
  for (const v of nodes.slice(1)) {
    await peers.fill(v.nodeName)
    await text(page.locator('.ant-select-dropdown:visible'), v.nodeName + ' · ' + v.nodeId).click()
    await peers.press('Escape')
  }
  await page.getByRole('combobox', { name: '对比属性 3' }).waitFor()
  await choose(page, '对比属性 1', '亮度 · brightness (%)')
  await page.getByText(/最近有效值参与对比 3 \/ 3/).waitFor()
  const chart = page.getByRole('img', { name: '同单位采样趋势' })
  await chart.waitFor()
  const ticks = await chart.locator('text').allTextContents()
  assert.ok(ticks.length === 3 && ticks.every(v => Number.isFinite(+v)) && new Set(ticks).size === 3)
  const cursor = page.getByRole('slider', { name: '核对采样时刻' })
  await cursor.press('End')
  await page.getByText(/此刻无采样 · 参考 .*前 /).first().waitFor()
  const legend = page.getByRole('group', { name: '曲线图例' })
  for (const [i, v] of nodes.entries()) {
    const isolate = button(legend, (i + 1) + ' · ' + v.nodeName)
    await isolate.click()
    assert.equal(await isolate.getAttribute('aria-pressed'), 'true')
    assert.equal(await chart.locator(':scope > g[stroke]').count(), 1)
  }
  await noOverflow(page)
  console.log('mixed trend Y ticks', ticks, 'three legend selections and asynchronous reference values')
}
