import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check, choose, enable, field, member, text } from './live.mjs'

// Groups, members and read-only access are real. Recorded metrics and
// historical group reports come from an isolated, deterministic fixture.
const browser = await launch()
try {
  await withHost('dist-ssh', async (url, code) => {
    assert.equal(new URL(url).hostname, '127.0.0.1')
    const viewport = { width: 1366, height: 900 }
    const admin = await browser.newPage({ viewport })
    const owner = await browser.newPage({ viewport })
    const page = await browser.newPage({ viewport })
    page.setDefaultTimeout(15000)
    const errors = [], downloads = [], exports = [], unexpected = []
    page.on('pageerror', err => errors.push(err.message))
    page.on('download', file => downloads.push(file.suggestedFilename()))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh')
    const author = await member(admin, owner, url, 'report-author', '盘点负责人')
    await assign(admin, url, author.id, '分组设置', ['nodes.read', 'nodes.types', 'nodes.create', 'nodes.manage', 'nodes.groups'])
    const servers = []
    for (const name of ['甲机', '乙机', '丙机']) {
      const saved = await api(owner, url, 'nodes/servers/save', { requestId: randomUUID(),
        change: { action: 'create', id: '', revision: 0, name, typeId: 'builtin.server', version: 1, endpoints: [] },
        profile: { tags: [], description: '', revision: 0 } })
      servers.push({ id: saved.id, revision: saved.revision, sceneRole: '' })
    }
    const change = { name: '三机巡检', servers: true, members: servers }
    const review = await api(owner, url, 'nodes/groups/review', { group: change })
    const group = await api(owner, url, 'nodes/groups/save', { group: change, token: review.token })
    const reader = await member(admin, page, url, 'report-reader', '盘点查看')
    await assign(admin, url, reader.id, '分组巡检查看', ['nodes.read', 'nodes.approve', 'ssh.read', 'ssh.collect'])
    const now = Date.UTC(2026, 11, 15, 1, 0, 0)
    const sample = kernel => ({ kernel, system: 'Linux', disks: [], load: [], unavailable: [], privateMemo: 'must-not-export' })
    const report = (id, version, time, kernels) => ({
      id, version, createdAt: time, scheduled: true,
      items: servers.map(({ id }, i) => ({
        serverId: id, collection: { attemptedAt: time - 1, sampledAt: time, status: kernels[i] ? 'ready' : 'timeout' },
        sample: kernels[i] ? sample(kernels[i]) : undefined,
      })),
    })
    const latest = report('A'.repeat(26), 1, now, ['6.1', '6.2', ''])
    const older = report('B'.repeat(26), 1, now - 60000, ['6.0', '6.2', '6.1'])
    const initial = report('C'.repeat(26), 0, now - 120000, ['6.1', '6.2', '6.1'])
    const state = { groupId: group.id, groupRevision: group.revision, version: 1, canManage: false, stale: false, intervalMinutes: 0,
      baselines: [{ version: 1, fields: ['kernel'], referenceId: servers[0].id, reportId: initial.id, confirmedAt: now - 100000, sample: sample('6.1') }],
      reports: [latest, older, initial] }
    const base = url + '/api/v1/ssh'
    const reply = (route, json) => route.fulfill({ json })
    await page.route(base + '/metrics', route => {
      const { id } = route.request().postDataJSON()
      const limit = { low: 30, high: 80 }
      return reply(route, { settings: { target: { nodeId: id, nodeRevision: 1, revision: 1 }, enabled: false, intervalSeconds: 300,
        consecutive: 1, cpu: limit, memory: limit, disk: limit }, inspections: { revision: 1, intervalHours: 0, history: [] },
        points: [], events: [], canManage: false, canCollect: false })
    })
    await page.route(base + '/metrics/history', route => reply(route, { points: [], mounts: [], interfaces: [] }))
    let mode = 'ok'
    const release = Promise.withResolvers(), done = Promise.withResolvers()
    await page.route(base + '/inspection/group', async route => {
      const request = route.request().postDataJSON()
      if (request.action === 'view') return reply(route, state)
      if (request.action !== 'export') {
        unexpected.push(request.action)
        return route.fulfill({ status: 403, json: {} })
      }
      exports.push(request)
      if (mode === 'denied') return route.fulfill({ status: 403, json: {} })
      if (mode === 'changed') return reply(route, { ...state, reports: [older, initial] })
      if (mode === 'held') {
        await release.promise
        try { await reply(route, state) } finally { done.resolve() }
        return
      }
      return reply(route, state)
    })
    await page.goto(url + '/console/servers?view=compare&group=' + group.id)
    const panel = page.getByRole('region', { name: '分组盘点对比' })
    await text(panel, '符合 1 · 偏离 1 · 未知 1').waitFor()
    assert.equal(await button(page, '整组盘点').count(), 0)
    const download = async (name, suffix) => {
      const request = page.waitForEvent('download')
      await button(panel, name).click()
      const file = await request
      assert.equal(file.suggestedFilename(), 'group-inspection-' + latest.id + suffix + '.json')
      const raw = await readFile(await file.path(), 'utf8')
      await file.delete()
      assert.equal(raw.includes('must-not-export'), false)
      return JSON.parse(raw)
    }
    await choose(page, '筛选对比结果', '偏离（1）')
    await panel.locator('summary').filter({ hasText: '乙机' }).click()
    await panel.getByText(/保留记录中本轮偏离始于/).waitFor()
    assert.equal(await panel.locator('summary').count(), 1)
    const href = await panel.getByRole('link', { name: '服务器详情' }).getAttribute('href')
    assert.equal(new URL(href, url).searchParams.get('server'), servers[1].id)
    await check(panel, '仅显示差异、变更和未知项').click()
    const filtered = await download('导出筛选 JSON', '-filtered')
    assert.equal(filtered.scope, 'FILTERED')
    assert.equal(filtered.hosts.length, 1)
    assert.equal(filtered.hosts[0].fields.length, 1)
    assert.equal(filtered.hosts[0].fields[0].firstDifferentAt, older.createdAt)
    const all = await download('导出整份 JSON', '')
    assert.equal(all.scope, 'FULL')
    assert.equal(all.hosts.length, 3)
    assert.equal(all.hosts.find(v => v.name === '丙机').lastSuccessfulAt, older.createdAt)
    assert.deepEqual(all.counts, { MATCH: 1, DRIFT: 1, UNKNOWN: 1 })
    await choose(page, '筛选对比结果', '较上次变更（1）')
    await panel.locator('summary').filter({ hasText: '甲机' }).click()
    await text(panel, '较上次变更').waitFor()
    await field(panel, '筛选分组服务器').fill('无此服务器')
    await text(panel, '当前筛选条件下没有服务器。').waitFor()
    assert.ok(await button(panel, '导出筛选 JSON').isDisabled())
    await field(panel, '筛选分组服务器').fill('')
    for (const failure of ['changed', 'denied']) {
      mode = failure
      await button(panel, '导出整份 JSON').click()
      await page.getByText(failure === 'changed' ? /报告内容或比较依据已变化/ : /无法复核报告/).waitFor()
      assert.equal(downloads.length, 2)
      await button(page, '刷新报告').click()
      await text(panel, '符合 1 · 偏离 1 · 未知 1').waitFor()
    }
    mode = 'held'
    try {
      const endpoint = base + '/inspection/group'
      const pending = page.waitForRequest(r => r.url() === endpoint && r.postDataJSON().action === 'export')
      await button(panel, '导出整份 JSON').click()
      await pending
      const reload = page.waitForResponse(r => r.url() === endpoint && r.request().postDataJSON().action === 'view')
      await button(page, '刷新分组报告').click()
      await reload
      await text(panel, '符合 1 · 偏离 1 · 未知 1').waitFor()
    } finally { release.resolve() }
    await done.promise
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    assert.equal(downloads.length, 2)
    assert.equal(exports.length, 5)
    for (const request of exports) assert.deepEqual(request, {
      action: 'export', groupId: group.id, groupRevision: group.revision, reportId: latest.id, expectedVersion: 1,
    })
    assert.deepEqual(unexpected, [])
    assert.deepEqual(errors, [])
    await page.close()
    await admin.close()
    await owner.close()
  }, run => run('setup-code'), 'ssh')
  console.log('Read-only group inspection filters, JSON receipts and stale export guards passed')
} finally {
  await browser.close()
}
