import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, box, button, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

async function graphRun(page, url, name) {
  const draft = {
    nodes: [
      { id: 'start', type: 'engine.start', version: 1, sources: ['MANUAL'], x: 0, y: 0 },
      { id: 'end', type: 'engine.end', version: 1, sources: [], x: 200, y: 0 },
    ], edges: [{ from: 'start', to: 'end' }],
  }
  const { id, revision } = await api(page, url, 'engine/save', { name, draft })
  const { plan } = await api(page, url, 'engine/preview', { id, revision, name, draft })
  await api(page, url, 'engine/publish', { id, revision, digest: plan.digest })
  return api(page, url, 'engine/start', { id, version: 1, entry: 'start', key: 'log-test-' + id, inputs: [] })
}

async function targetLists(url, code) {
  const admin = await browser.newPage()
  const producer = await browser.newPage()
  const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
  const errors = []
  page.setDefaultTimeout(15000)
  page.on('pageerror', e => errors.push(e.name))
  await bootstrap(admin, url, code)
  await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'engine', 'services', 'logs', 'ops')
  const writer = await member(admin, producer, url, 'producer', '资源维护')
  const actor = await member(admin, page, url, 'collector', '日志采集')
  await assign(admin, url, writer.id, '准备资源', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read',
    'engine.create', 'engine.read', 'engine.edit', 'engine.publish', 'engine.run'])
  await assign(admin, url, actor.id, '登记权限', ['logs.read', 'logs.create', 'logs.collect'])
  const type = await api(producer, url, 'nodes/types/publish', {
    definition: { name: '独立主机', kind: 'server', schema: { properties: [], events: [], actions: [] } },
  })
  const host = name => api(producer, url, 'nodes/save', { change: {
    action: 'create', name, typeId: type.id, version: 1, endpoints: [],
  } })
  const node = await host('可见主机')
  const inventory = await host('仅资产可见')
  await host('隐藏主机')
  const run = await graphRun(producer, url, '可见流程')
  const hidden = await graphRun(producer, url, '隐藏流程')
  // Create more authorized runs than fit on the first task page.
  const expected = [run.id]
  for (let i = 0; i < 30; i++) {
    const next = await api(producer, url, 'engine/start', { id: run.graphId, version: 1, entry: 'start', key: 'newer-' + i, inputs: [] })
    expected.push(next.id)
  }

  const queries = []
  page.on('request', r => {
    const path = new URL(r.url()).pathname
    if (['/api/v1/nodes', '/api/v1/engine/tasks', '/api/v1/services'].includes(path)) queries.push(path)
  })
  const start = async () => {
    await page.goto(url + '/console/logs')
    await button(page, '设置第一个来源').click()
    await field(page, '来源名称').fill('运行采集')
  }
  // A member with no inventory or graph read grant can enter a known ID.
  // The server independently rejects the attempt, before issuing a ticket.
  await start()
  await choose(page, '来源类型', '执行图任务')
  await text(page, '暂无可选目标。可手填目标标识，复核时会检查采集授权。').waitFor()
  assert.equal(await box(page, '可选目标').count(), 0)
  const target = field(page, '目标标识')
  await target.fill(hidden.id)
  await button(page, '复核采集').click()
  const dialog = await settledDialog(page)
  await field(dialog, '当前登录密码').fill(actor.password)
  const [denied] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/logs/review')),
    button(dialog, '验证身份').click(),
  ])
  assert.equal(denied.status(), 403)
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  await button(page, '取消').click()
  assert.deepEqual(queries, [])

  await assign(admin, url, actor.id, '可读运维', ['nodes.read', 'ops.read'],
    { project: 'inventory', environment: 'server', node: node.id, object: node.id })
  await assign(admin, url, actor.id, '仅看资产', ['nodes.read'],
    { project: 'inventory', environment: 'server', node: inventory.id, object: inventory.id })
  await assign(admin, url, actor.id, '仅一个流程', ['engine.read'],
    { project: 'engine', environment: 'graph', node: run.graphId, object: run.graphId })
  await start()
  for (const [kind, path] of [['主机文件', '/var/log/app/main.log'], ['系统日志', 'example.service']]) {
    const [response] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith('/api/v1/nodes')),
      choose(page, '来源类型', kind),
    ])
    assert.deepEqual((await response.json()).map(v => v.id).sort(), [node.id, inventory.id].sort())
    assert.equal(await target.inputValue(), '')
    await choose(page, '可选目标', '可见主机 · ' + node.id.slice(-8))
    assert.equal(await target.inputValue(), node.id)
    assert.equal((await page.content()).includes('隐藏主机'), false)
    await field(page, '采集位置').fill(path)
    await noOverflow(page)
  }
  await choose(page, '来源类型', '运维输出')
  assert.equal(await field(page, '采集位置').count(), 0)
  await box(page, '可选目标').press('Enter')
  const list = page.locator('.ant-select-dropdown:visible').last()
  await text(list, '可见主机 · ' + node.id.slice(-8)).waitFor()
  assert.equal(await list.getByText(/仅资产可见|隐藏主机/).count(), 0)
  await text(list, '可见主机 · ' + node.id.slice(-8)).click()
  assert.equal(await target.inputValue(), node.id)
  const tasks = () => page.waitForResponse(r => r.url().endsWith('/engine/tasks'))
  const [recent] = await Promise.all([tasks(), choose(page, '来源类型', '执行图任务')])
  assert.equal(await target.inputValue(), '')
  const firstPage = await recent.json()
  assert.ok(firstPage.more && firstPage.items.every(v => v.object === run.graphId))
  const earlier = () => button(page, '更早运行').click()
  const [older] = await Promise.all([tasks(), earlier()])
  const secondPage = await older.json()
  assert.ok(!secondPage.more && secondPage.items.length === 1)
  assert.deepEqual([...firstPage.items, ...secondPage.items].map(v => v.id).sort(), expected.sort())
  const selected = secondPage.items[0].id
  await choose(page, '可选目标', '可见流程 · v1 · ' + selected.slice(-8))
  await button(page, '较新运行').click()
  assert.equal(await target.inputValue(), '')
  await earlier()
  await choose(page, '可选目标', '可见流程 · v1 · ' + selected.slice(-8))
  assert.equal(await target.inputValue(), selected)
  assert.equal((await page.content()).includes('隐藏流程'), false)
  await button(page, '复核采集').click()
  await apply(page, actor.password)
  await text(page, '已保存 运行采集 · 修订 1').waitFor()
  await noOverflow(page)
  assert.deepEqual(errors, [])
  console.log('Scoped host, journal, operation and paged graph log targets, manual fallback and independent denial passed')
}

const browser = await launch()
const server = createServer((_, response) => { response.writeHead(200); response.end('secret body') })
server.listen(0, '127.0.0.1')
await once(server, 'listening')
try {
  await withHost('dist-logs', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 800 } })
    const other = await browser.newPage()
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'services', 'logs')
    const owner = await member(admin, page, url, 'collector', '采集员')
    const reader = await member(admin, other, url, 'reader', '值班员')
    await assign(admin, url, owner.id, '来源维护', ['logs.read', 'logs.create', 'logs.collect', 'logs.manage', 'logs.filter', 'logs.export', 'services.read', 'services.probe', 'services.create'])
    await assign(admin, url, reader.id, '来源只读', ['logs.read', 'services.read'])
    const policy = { name: '入口', owner: '东区', intervalSeconds: 30, failures: 2, enabled: false, addresses: [
      { source: 'http', label: '东区', target: 'http://127.0.0.1:' + server.address().port + '/health', timeoutMs: 2000, expectedStatus: 200 },
    ] }
    const { token } = await api(page, url, 'services/review', { policy, proof: { password: owner.password } })
    const saved = await api(page, url, 'services/apply', { policy, token })
    const probe = () => api(page, url, 'services/probe', { id: saved.id, revision: saved.revision })
    await probe()
    await other.goto(url + '/console/logs')
    await text(other, '请联系管理员分配日志读取范围，登记来源还需要日志源登记权限。').waitFor()
    assert.equal(await button(other, '登记日志源').count(), 0)
    await page.goto(url + '/console/logs')
    await button(page, '设置第一个来源').click()
    await field(page, '来源名称').fill('观察入口')
    await choose(page, '可选目标', '入口 · ' + saved.id.slice(-8))
    assert.equal(await field(page, '目标标识').inputValue(), saved.id)
    await noOverflow(page)
    await button(page, '复核采集').click()
    await apply(page, owner.password)
    await button(page, '查看日志').click()
    const records = page.getByRole('region', { name: '脱敏记录' })
    await records.getByText(/status=200/).waitFor()
    await noOverflow(page)
    await button(page, '暂停跟随').click()
    await probe()
    await page.waitForResponse(r => r.url().endsWith('/logs/renew'))
    assert.equal(await records.getByText(/status=200/).count(), 1)
    await page.route('**/logs/poll', route => route.abort(), { times: 1 })
    await button(page, '跟随日志').click()
    await page.getByText(/正在从上次位置重连/).waitFor()
    await records.getByText(/status=200/).nth(1).waitFor()
    await field(page, '筛选日志').fill('good')
    await button(page, '重新订阅').click()
    await records.getByText(/status=200/).nth(1).waitFor()
    const [file] = await Promise.all([page.waitForEvent('download'), button(page, '导出窗口').click()])
    const data = readFileSync(await file.path(), 'utf8')
    assert.equal(data.split('\n').length, 2)
    assert.ok(data.includes('status=200') && !data.includes('secret body') && !data.includes('/health'))
    await other.goto(url + '/console/logs')
    await button(other, '查看日志').click()
    await other.getByText(/status=200/).first().waitFor()
    assert.equal(await button(other, '导出窗口').count(), 0)
    assert.equal(await field(other, '筛选日志').count(), 0)
    await Promise.all([other.waitForResponse(r => r.url().endsWith('/logs/close')), button(other, '关闭查看').click()])
    await button(page, '设置').click()
    await page.getByRole('switch', { name: '允许采集' }).click()
    await button(page, '复核采集').click()
    await apply(page, owner.password)
    await text(page, '已停用').waitFor()
    assert.deepEqual(errors, [])
    console.log('Standalone logs, pause, reconnect, filtered export, revoke, narrow layout passed')
  }, run => run('setup-code'), 'logs', { monitorLoopback: true })
  await withHost('dist-complete', targetLists, run => run('setup-code'), 'complete')
} finally {
  server.close()
  await browser.close()
}
