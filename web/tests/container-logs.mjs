// Invoked from TestContainerLogConsole with a disposable loopback host.
import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { acknowledge, api, button, choose, field, noOverflow, settledDialog, text } from './live.mjs'

const { TEST_CONTAINER_URL: url, TEST_CONTAINER_LOGIN: password } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password)
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 320, height: 800 } })
  page.setDefaultTimeout(12000)
  const errors = []
  page.on('pageerror', err => errors.push(err.name))
  const requests = []
  page.on('request', r => {
    if (/\/(containers\/inventory|logs\/(apply|review|poll))$/.test(r.url())) requests.push(new URL(r.url()).pathname)
  })
  await api(page, url, 'login', { space: 'east', handle: 'integrator', password })
  await page.goto(url + '/console/logs')
  await button(page, '登记日志源').click()
  await field(page, '来源名称').fill('应用日志')
  await choose(page, '来源类型', '容器')
  const [result] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/api/v1/containers')),
    choose(page, '所属项目', 'container project'),
  ])
  const { targets } = await result.json()
  const host = targets.find(t => t.stage === 'production')
  const dest = targets.find(t => t.stage === 'test')
  const target = field(page, '目标标识')
  const id = field(page, '采集位置')
  await choose(page, '部署目标', host.name + ' · 生产 · ' + host.targetId.slice(-8))
  assert.equal(await target.inputValue(), host.targetId)
  for (const selector of ['app', 'c'.repeat(12), 'C'.repeat(64), 'c'.repeat(65)]) {
    await id.fill(selector)
    assert.ok(await button(page, '保存日志源').isDisabled())
  }
  await id.fill('c'.repeat(64))
  await choose(page, '部署目标', dest.name + ' · 测试 · ' + dest.targetId.slice(-8))
  assert.equal(await id.inputValue(), '')
  await choose(page, '部署目标', host.name + ' · 生产 · ' + host.targetId.slice(-8))
  assert.deepEqual(requests, [])
  await button(page, '通过 SSH 查询容器').click()
  await choose(page, '选择容器', 'app · ' + 'c'.repeat(12))
  assert.equal(await id.inputValue(), 'c'.repeat(64))
  assert.deepEqual(requests, ['/api/v1/containers/inventory'])
  await noOverflow(page)
  await page.getByRole('switch', { name: '允许采集' }).click()
  await button(page, '保存并启用').click()
  const dialog = await settledDialog(page)
  await dialog.getByText(new RegExp(host.targetId + ' ' + 'c'.repeat(64))).waitFor()
  await noOverflow(page)
  await acknowledge(page, '/logs/review')
  await text(page, '已保存 应用日志 · 修订 1').waitFor()
  assert.deepEqual(requests, ['/api/v1/containers/inventory', '/api/v1/logs/review', '/api/v1/logs/apply'])
  await button(page, '查看日志').click()
  const records = page.getByRole('region', { name: '脱敏记录' })
  await records.getByText(/已脱敏/).first().waitFor()
  await records.getByText(/started/).first().waitFor()
  assert.ok(!(await page.locator('body').innerText()).includes('password=private'))
  await noOverflow(page)
  await button(page, '关闭查看').click()

  // A name link is not allowed to silently select the existing pinned ID.
  const position = requests.length
  await page.goto(url + '/console/logs?' + new URLSearchParams({ project: host.projectId, target: host.targetId, container: 'app' }))
  await button(page, '为此目标设置来源').click()
  assert.equal(await target.inputValue(), host.targetId)
  assert.equal(await id.inputValue(), 'app')
  await page.getByRole('switch', { name: '允许采集' }).click()
  await page.getByRole('checkbox', { name: '后台自动采集' }).check()
  await button(page, '保存并启用').click()
  await (await settledDialog(page)).getByText(/name:app/).waitFor()
  assert.equal(requests.slice(position).filter(v => !v.endsWith('/poll')).length, 0)
  await noOverflow(page)
  // The same named source can be set up and stopped from the deployment card.
  await page.goto(url + '/console/projects?project=' + host.projectId + '&tab=delivery&panel=services')
  await page.getByRole('button', { name: '设置自动日志' }).first().click()
  await field(page, '日志匹配名称').fill('orders-api')
  await noOverflow(page)
  await button(page, '预览采集设置').click()
  await (await settledDialog(page)).getByText(/orders-api/).first().waitFor()
  const [save] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/api/v1/logs/apply')), acknowledge(page, '/logs/review'),
  ])
  const source = await save.json()
  assert.equal(source.projectId, host.projectId)
  assert.equal(source.target, source.deploymentId)
  assert.equal(source.selector, 'name:orders-api')
  assert.equal(source.follow, true)
  await button(page, '停用采集').click()
  await acknowledge(page, '/logs/review')
  await button(text(page, 'orders-api').locator('..'), '开启自动采集').waitFor()
  await noOverflow(page)
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
