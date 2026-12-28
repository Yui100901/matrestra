import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { api, assign, button, check, choose, enable, member, text } from './live.mjs'
import { launch, withHost } from './runtime.mjs'

// Normal desktop only. Access controls, personal subscriptions and inbox
// writes all use a local installation with no SMTP channel or SSH target.
const browser = await launch()
try {
  await withHost('dist-complete', async (url, _, runtime) => {
    const viewport = { width: 1366, height: 900 }
    const admin = await browser.newPage({ viewport })
    const page = await browser.newPage({ viewport })
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', err => errors.push(err.message))
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers', 'notifications')
    const project = async name => (await api(admin, url, 'projects/apply', { change: { action: 'create', name } })).id
    const projectId = await project('自动任务测试')
    const other = await project('不可见项目')
    const reader = await member(admin, page, url, 'subscriber', '普通订阅成员', 'default')
    await assign(admin, url, reader.id, '站内通知', ['notifications.receive'])
    const grant = await assign(admin, url, reader.id, '单项目任务', [
      'projects.read', 'delivery.read', 'delivery.build', 'delivery.artifacts', 'delivery.protect', 'containers.read',
    ], { project: projectId, environment: 'workspace', node: 'workspace', object: projectId })
    const read = () => api(page, url, 'notifications/inbox', {})
    const write = url + '/api/v1/notifications/inbox/subscription'
    const changed = () => page.waitForResponse(r => r.url() === write && r.request().method() === 'PUT' && r.ok())
    assert.equal((await api(page, url, 'notifications/email')).verified, false)
    const initial = await read()
    assert.equal(initial.projects.length, 1)
    assert.equal(initial.projects[0].id, projectId)
    assert.equal(JSON.stringify(initial).includes(other), false)
    const rejected = await page.request.put(write, { data: { ...initial.subscription, projectStages: [{ projectId: other, stage: 'build' }] } })
    assert.equal(rejected.status(), 403)
    await page.goto(url + '/console/notifications')
    await button(page, '站内订阅').click()
    await text(page, '自动任务测试').waitFor()
    assert.equal(await text(page, '不可见项目').count(), 0)
    const stages = ['构建', '部署', '回滚', '数据保护']
    for (const [index, stage] of stages.entries()) {
      const field = check(page, '自动任务测试 ' + stage)
      assert.equal(await field.isChecked(), false)
      const saved = changed()
      await field.click()
      await saved
      await text(page, '项目自动任务 · 已订阅 ' + (index + 1) + ' 项').waitFor()
      assert.equal(await field.isChecked(), true)
    }
    const saveLevel = changed()
    await choose(page, '订阅级别', '警告及故障')
    await saveLevel
    const current = await read()
    assert.equal(current.subscription.minimum, 'warning')
    assert.deepEqual(current.subscription.projectStages.map(v => v.stage).sort(), ['build', 'deploy', 'protection', 'rollback'])
    await page.reload()
    await button(page, '站内订阅').click()
    await text(page, '项目自动任务 · 已订阅 4 项').waitFor()
    const off = changed()
    await check(page, '自动任务测试 部署').click()
    await off
    await text(page, '项目自动任务 · 已订阅 3 项').waitFor()
    await choose(page, '消息来源', '项目自动任务')
    await text(page, '暂无匹配的站内消息').waitFor()

    // Simulate an old client-side inbox row. The real mark/read API has no
    // corresponding authorized receipt and must prevent navigation.
    const stale = await read()
    const fake = { id: 'f'.repeat(64), source: 'projects', target: 'B'.repeat(26), projectId, stage: 'build',
      name: '自动任务测试', kind: 'failed', at: Date.now(), readAt: 1, level: 'failure', graphId: 'C'.repeat(26),
      runId: 'D'.repeat(26), version: 1 }
    await page.route(url + '/api/v1/notifications/inbox', route => route.fulfill({
      json: { ...stale, items: [fake], total: 1 },
    }), { times: 1 })
    await button(page, '刷新消息').click()
    await text(page, '构建 · 失败').waitFor()
    const denied = page.waitForResponse(r => r.url().endsWith('/notifications/inbox/read'))
    await button(page, '查看本次运行').click()
    assert.equal((await denied).status(), 403)
    await text(page, '暂无匹配的站内消息').waitFor()
    assert.equal(new URL(page.url()).pathname, '/console/notifications')
    // Simulate an authorized schedule result after the denied stale row.
    // Only its receipt and protection job use fixtures. Project selection,
    // navigation and permission checks still use the isolated host.
    const receipt = { ...fake, id: 'e'.repeat(64), stage: 'protection', service: 'db', target: 'E'.repeat(26) }
    const result = { ...stale, items: [receipt], total: 1 }
    const inbox = url + '/api/v1/notifications/inbox'
    await page.route(inbox, route => route.fulfill({ json: result }), { times: 1 })
    await page.route(inbox + '/read', route => route.fulfill({ json: result }), { times: 1 })
    const protection = url + '/api/v1/delivery/protection'
    await page.route(protection, route => route.fulfill({ json: {
      jobs: [{ id: receipt.target, kind: 'backup', trigger: 'schedule', createdAt: 100, finishedAt: 200, status: 'failed', reason: 'operation' }],
      jobCount: 1, copies: [], copyCount: 0, nextAt: 0, stale: false,
    } }))
    await button(page, '刷新消息').click()
    await text(page, '数据保护 · 失败').waitFor()
    const linkCheck = page.waitForRequest(r => r.url() === inbox + '/read')
    const detail = page.waitForRequest(r => r.url() === protection)
    await button(page, '查看数据保护').click()
    assert.deepEqual((await linkCheck).postDataJSON(), { ids: [receipt.id], query: {} })
    assert.deepEqual((await detail).postDataJSON(), { projectId, service: 'db', jobId: receipt.target, copyOffset: 0, jobOffset: 0 })
    await text(page, '任务编号 ' + receipt.target).waitFor()
    await text(page, '返回全部记录').waitFor()
    assert.equal(new URL(page.url()).searchParams.get('protectionJob'), receipt.target)
    assert.equal(await button(page, '立即备份').count(), 0)
    await page.goto(url + '/console/notifications')
    await button(page, '站内订阅').click()
    await text(page, '自动任务测试').waitFor()
    // A successful response captured before access is revoked must not
    // navigate a replacement permission view when it finally arrives.
    const release = Promise.withResolvers()
    const finished = Promise.withResolvers()
    await page.route(inbox, route => route.fulfill({ json: result }), { times: 1 })
    await page.route(inbox + '/read', async route => {
      await release.promise
      try { await route.fulfill({ json: result }) } finally { finished.resolve() }
    }, { times: 1 })
    await button(page, '刷新消息').click()
    await text(page, '数据保护 · 失败').waitFor()
    const pending = page.waitForRequest(r => r.url() === inbox + '/read')
    try {
      await button(page, '查看数据保护').click()
      await pending
      await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
      await text(page, '数据保护 · 失败').waitFor({ state: 'hidden' })
    } finally { release.resolve() }
    await finished.promise
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    assert.equal(new URL(page.url()).pathname, '/console/notifications')
    assert.equal(await text(page, '自动任务测试').count(), 0)
    const withdrawn = await read()
    assert.equal(JSON.stringify(withdrawn).includes(projectId), false)
    assert.equal((await api(page, url, 'notifications/deliveries', {})).items.length, 0)
    assert.deepEqual(errors, [])
    await page.close()
    await admin.close()
  }, undefined, 'complete')
  console.log('Project result subscriptions, scoped stages and stale navigation passed')
} finally {
  await browser.close()
}
