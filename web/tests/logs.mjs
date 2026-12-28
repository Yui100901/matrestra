import { searchSources } from './log-source-search.mjs'
import { logOrigins } from './log-origin.mjs'
import { scope } from '../src/features/logs/sources.ts'
import { registeredRuns } from './log-registered-runs.mjs'
import { monitorSaves } from './monitor-saves.mjs'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, box, button, choose, enable, field, identifier, member, noOverflow, settledDialog, text, verifyCopy } from './live.mjs'

// Only exact project, target and selector matches can open a runtime log.
{
  const retained = { id: 'source-1', retentionDays: 7 }
  const history = query => scope(new URLSearchParams(query), [retained])
  assert.equal(history('source=source-1&open=history').source, retained)
  for (const query of ['source=source-1&open=history&open=1', 'open=history', 'node=server&open=history', 'source=missing&open=history']) {
    assert.ok(history(query).missing)
  }
  const journal = { kind: 'journal', target: 'server', selector: 'web@1.service' }
  const container = { kind: 'container', target: 'dest', selector: 'name:web', projectId: 'app' }
  const local = { kind: 'container', target: 'server.server', selector: 'name:web' }
  const match = query => scope(new URLSearchParams(query), [journal, container, local])
  assert.deepEqual(match('node=server').items, [journal, local])
  assert.deepEqual(match('node=dest').items, [])
  assert.equal(match('node=server&unit=web%401.service').source, journal)
  assert.equal(match('project=app&target=dest&container=web').source, container)
  assert.equal(match('project=other&target=dest&container=web').source, undefined)
  assert.equal(match('node=server&unit=web.service').preset.selector, 'web.service')
  for (const query of ['node=server&unit=*.service', 'node=server&unit=web.service&unit=test.service',
    'project=app&target=dest&container=../web', 'service=bad&unit=web.service', 'target=dest&container=web']) {
    assert.equal(match(query).missing, true)
  }
}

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
  await page.getByText(/当前账号无权查询服务/).waitFor()
  await choose(page, '来源类型', '执行图任务')
  await page.getByText(/当前账号无权查询执行图任务/).waitFor()
  assert.equal(await box(page, '可选目标').count(), 0)
  const target = field(page, '目标标识')
  const allow = page.getByRole('switch', { name: '允许采集' })
  const confirm = button(page, '保存并启用')
  const noWrite = []
  const observe = req => {
    const path = new URL(req.url()).pathname
    if (/\/(authenticator|logs\/(review|apply))$/.test(path)) noWrite.push(path)
  }
  page.on('request', observe)
  for (const id of [' ', '示例 错误编号', 'a b', '.first', 'A'.repeat(65)]) {
    await target.fill(id)
    await target.press('Enter')
    const save = button(page, '保存日志源')
    assert.ok(await save.isDisabled())
    await save.evaluate(b => b.click())
    await page.getByText(/请输入 1 至 64 位运行编号/).waitFor()
    assert.equal(await field(page, '来源名称').inputValue(), '运行采集')
    assert.equal(await page.getByRole('dialog').count(), 0)
  }
  await allow.click()
  assert.ok(await confirm.isDisabled())
  await confirm.evaluate(b => b.click())
  assert.deepEqual(noWrite, [])
  page.off('request', observe)
  await target.fill(hidden.id)
  await confirm.click()
  const dialog = await settledDialog(page)
  assert.equal(await field(dialog, '当前登录密码').count(), 0)
  const [denied] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/logs/review')),
    button(dialog, '确认执行').click(),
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
  await assign(admin, url, actor.id, '服务查看', ['services.read'])
  const reader = await assign(admin, url, actor.id, '仅一个流程', ['engine.read'],
    { project: 'engine', environment: 'graph', node: run.graphId, object: run.graphId })
  await page.route('**/api/v1/services', r => r.fulfill({ status: 503, json: { code: 'unavailable' } }), { times: 1 })
  await start()
  await page.getByText(/服务列表读取失败/).waitFor()
  await button(page, '重试').click()
  await page.getByText(/暂无可选服务/).waitFor()
  await page.getByRole('link', { name: '前往服务监控' }).waitFor()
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
  await page.setViewportSize({ width: 320, height: 840 })
  const tasks = (id = '') => page.waitForResponse(r => r.url().endsWith('/engine/tasks') && (r.request().postDataJSON().runId ?? '') === id)
  const [recent] = await Promise.all([tasks(), choose(page, '来源类型', '执行图任务')])
  assert.equal(await target.inputValue(), '')
  await allow.click()
  for (const id of ['0', 'a.-_' + 'Z'.repeat(60)]) {
    await target.clear()
    await target.focus()
    const [res] = await Promise.all([tasks(id), page.keyboard.insertText(id)])
    assert.deepEqual(await res.json(), { items: [], more: false })
    await page.getByText(/未找到可见运行/).waitFor()
    assert.equal(await page.getByText(/请输入 1 至 64 位运行编号/).count(), 0)
    assert.ok(await confirm.isEnabled())
  }
  for (const id of ['0', hidden.id]) {
    const rejected = await api(page, url, 'logs/apply', { source: { name: '不应写入', kind: 'task', target: id } }, 403)
    assert.equal(rejected.code, 'permission_denied')
  }
  await api(page, url, 'logs/apply', { source: { name: '不应写入', kind: 'task', target: '包含 空格' } }, 400)
  await target.clear()
  const firstPage = await recent.json()
  assert.ok(firstPage.more && firstPage.items.every(v => v.object === run.graphId))
  const earlier = () => button(page, '更早运行').click()
  const [older] = await Promise.all([tasks(), earlier()])
  const secondPage = await older.json()
  assert.ok(!secondPage.more && secondPage.items.length === 1)
  assert.deepEqual([...firstPage.items, ...secondPage.items].map(v => v.id).sort(), expected.sort())
  const selected = secondPage.items[0]
  const recentRun = firstPage.items[0]
  assert.equal(selected.name, recentRun.name)
  assert.notEqual(selected.startedAt, recentRun.startedAt)
  assert.ok(firstPage.items.some(v => v.id === run.id && v.startedAt === run.startedAt) ||
    selected.id === run.id && selected.startedAt === run.startedAt)
  const summary = page.getByRole('group', { name: '目标运行' })
  const select = box(page, '可选目标')
  const option = id => list.locator('.ant-select-item-option').filter({ has: identifier(page, id) })
  const checkRun = async (area, item) => {
    await identifier(area, item.id).waitFor()
    assert.equal(await identifier(area, item.id).textContent(), item.id.slice(0, 4) + '…' + item.id.slice(-6))
    await text(area, '可见流程 · v1').waitFor()
    assert.equal(await area.locator('time').getAttribute('datetime'), new Date(item.startedAt).toISOString())
    assert.match(await area.innerText(), /启动于 .+ · 成功/)
  }
  await select.press('Enter')
  await checkRun(option(selected.id), selected)
  await verifyCopy(page, '复制运行编号', selected.id, option(selected.id))
  assert.equal(await target.inputValue(), '')
  await text(option(selected.id), selected.name).click()
  await checkRun(summary, selected)
  await Promise.all([tasks(), button(page, '较新运行').click()])
  assert.equal(await target.inputValue(), selected.id)
  let release
  const delayed = new Promise(done => { release = done })
  await page.route('**/engine/tasks', async route => {
    const response = await route.fetch()
    await delayed
    await route.fulfill({ response })
  }, { times: 1 })
  const late = tasks(hidden.id)
  await Promise.all([page.waitForRequest(r => r.url().endsWith('/engine/tasks') && r.postDataJSON().runId === hidden.id), target.fill(hidden.id)])
  await target.fill('.bad')
  await page.getByText(/请输入 1 至 64 位运行编号/).waitFor()
  assert.equal(await summary.count(), 0)
  await target.fill(recentRun.id)
  await checkRun(summary, recentRun)
  release()
  await late
  await checkRun(summary, recentRun)
  const [invisible] = await Promise.all([tasks(hidden.id), target.fill(hidden.id)])
  assert.deepEqual(await invisible.json(), { items: [], more: false })
  await page.getByText(/未找到可见运行/).waitFor()
  assert.equal(await summary.count(), 0)
  assert.equal(await page.getByRole('link', { name: '查看原运行' }).count(), 0)
  await target.clear()
  await select.press('Enter')
  await select.fill('可见流程')
  await checkRun(option(recentRun.id), recentRun)
  assert.equal(await option(selected.id).count(), 0)
  await page.route('**/engine/tasks', r => r.fulfill({ status: 503, json: { code: 'unavailable' } }), { times: 1 })
  await select.fill(selected.id)
  await list.getByText(/运行查询失败/).waitFor()
  const [found] = await Promise.all([tasks(selected.id), button(list, '重试').click()])
  assert.deepEqual((await found.json()).items, [selected])
  await checkRun(option(selected.id), selected)
  await text(option(selected.id), selected.name).click()
  await checkRun(summary, selected)
  assert.equal(await target.inputValue(), selected.id)
  assert.equal((await page.content()).includes('隐藏流程'), false)
  await noOverflow(page)
  const [original] = await Promise.all([
    page.waitForEvent('popup'), summary.getByRole('link', { name: '查看原运行' }).click(),
  ])
  try {
    await text(original, '运行结果 · 成功').waitFor()
    assert.equal(new URL(original.url()).searchParams.get('graph'), run.graphId)
    assert.equal(new URL(original.url()).searchParams.get('run'), selected.id)
    await identifier(original, selected.id).first().waitFor()
  } finally { await original.close() }
  assert.equal(await target.inputValue(), selected.id)
  // Permissions can change between selection and opening the confirmation.
  await page.route('**/engine/tasks', r => r.fulfill({ status: 403, json: { code: 'permission_denied' } }), { times: 1 })
  await confirm.click()
  const stale = await settledDialog(page)
  await stale.getByText(/当前账号无权查询执行图任务/).waitFor()
  assert.equal((await page.content()).includes('可见流程'), false)
  assert.equal(await stale.getByRole('link', { name: '查看原运行' }).count(), 0)
  await button(stale, '取消').click()
  await stale.waitFor({ state: 'hidden' })
  await checkRun(summary, selected)
  await Promise.all([tasks(selected.id), confirm.click()])
  const review = await settledDialog(page)
  await checkRun(review, selected)
  await verifyCopy(page, '复制运行编号', selected.id, review)
  await noOverflow(page)
  await acknowledge(page, '/logs/review')
  await text(page, '已保存 运行采集 · 修订 1').waitFor()
  await identifier(page, selected.id).first().waitFor()
  await verifyCopy(page, '复制采集目标编号', selected.id)
  await registeredRuns(page, url, selected, recentRun, firstPage.items.slice(1, 11), checkRun)
  await api(admin, url, 'iam/bindings/revoke', { id: reader.id, revision: reader.revision })
  await start()
  queries.length = 0
  await choose(page, '来源类型', '执行图任务')
  await page.getByText(/当前账号无权查询执行图任务/).waitFor()
  await target.fill(selected.id)
  await allow.click()
  await confirm.click()
  const revoked = await settledDialog(page)
  await revoked.getByText(/当前账号无权查询执行图任务/).waitFor()
  assert.equal(await summary.count(), 0)
  assert.equal((await page.content()).includes('可见流程'), false)
  assert.ok(!queries.includes('/api/v1/engine/tasks'))
  await noOverflow(page)
  assert.deepEqual(errors, [])
  console.log('Scoped host and operation targets, service retry, exact graph search, review, copy, return and revocation passed')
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
    const saved = await api(page, url, 'services/apply', { policy })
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
    await page.getByRole('switch', { name: '允许采集' }).click()
    await button(page, '保存并启用').click()
    await acknowledge(page, '/logs/review')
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
    await choose(page, '按日志级别筛选', '错误')
    await records.getByText(/当前窗口没有/).waitFor()
    await button(page, '重置范围').click()
    await records.getByText(/status=200/).nth(1).waitFor()
    await field(page, '筛选日志').fill('采样有效')
    await button(page, '重新订阅').click()
    await records.getByText(/status=200/).nth(1).waitFor()
    const [file] = await Promise.all([page.waitForEvent('download'), button(page, '导出窗口').click()])
    const data = readFileSync(await file.path(), 'utf8')
    assert.equal(data.split('\n').length, 2)
    assert.ok(data.includes('服务正常 · HTTP 200') && data.includes('采样有效') && data.includes('status=200') && !data.includes('secret body') && !data.includes('/health'))
    const active = (await api(page, url, 'logs')).items[0]
    await other.goto(url + '/console/logs?source=' + active.id + '&open=1')
    await other.getByText(/status=200/).first().waitFor()
    assert.equal(await button(other, '导出窗口').count(), 0)
    assert.equal(await field(other, '筛选日志').count(), 0)
    await Promise.all([other.waitForResponse(r => r.url().endsWith('/logs/close')), button(other, '关闭查看').click()])
    await button(page, '设置').click()
    await page.getByRole('switch', { name: '允许采集' }).click()
    await button(page, '保存并停用').click()
    const cancelled = await settledDialog(page)
    await button(cancelled, '取消').click()
    await cancelled.waitFor({ state: 'hidden' })
    assert.equal((await api(page, url, 'logs')).items[0].available, true)
    await button(page, '保存并停用').click()
    await acknowledge(page, '/logs/review')
    await text(page, '已停用').waitFor()
    await searchSources(browser, admin, page, other, url, saved, policy)
    assert.deepEqual(errors, [])
    console.log('Standalone logs, pause, reconnect, filtered export, revoke, narrow layout passed')
  }, run => run('setup-code'), 'logs', { monitorLoopback: true })
  await monitorSaves(browser)
  await logOrigins(browser, graphRun, server.address().port)
  await withHost('dist-complete', targetLists, run => run('setup-code'), 'complete')
} finally {
  server.close()
  await browser.close()
}
