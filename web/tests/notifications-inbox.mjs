import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'
import { withConnectedServer } from './connected-server.mjs'
import { api, assign, button, check, choose, noOverflow, text } from './live.mjs'
import { launch } from './runtime.mjs'

async function waitFor(read, ready) {
  for (let i = 0; i < 80; i++) {
    const result = await read()
    if (ready(result)) return result
    await delay(250)
  }
  throw new Error('Local fixture did not finish')
}

export async function checkInbox(browser) {
  await withConnectedServer(browser, 'complete', async ({ admin, page, guest, user, reader, url, call, host, target }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    const errors = []
    page.on('pageerror', error => errors.push(error.name))
    const id = target.nodeId
    const inbox = () => call('notifications/inbox', {})
    const monitor = ['nodes.read', 'ssh.read', 'ssh.collect', 'notifications.receive']
    await assign(admin, url, user.id, '接收状态通知', monitor)
    await assign(admin, url, reader.id, '核对状态通知', monitor)
    const grant = await assign(admin, url, user.id, '配置与执行命令', ['nodes.read', 'ops.read', 'ops.configure', 'ops.command', 'ssh.read', 'ssh.use'])
    assert.equal((await call('notifications/email')).verified, false)
    const metrics = () => call('ssh/metrics', { id })
    const { settings } = await metrics()
    await call('ssh/metrics/settings', { ...settings, enabled: true, consecutive: 1, intervalSeconds: 300 })
    await waitFor(metrics, v => v.points.length)
    await host.control('full-disks')
    await call('ssh/collect', target)
    await host.control('recover-data')
    await call('ssh/collect', target)
    const { policy } = await call('ops/settings', { id })
    policy.root = '/srv/ops'
    policy.commands.push({ id: 'clock', description: '时间', args: ['/usr/bin/date'], timeoutSeconds: 3, presets: [] })
    const review = await call('ops/settings/review', policy)
    await call('ops/settings/apply', { policy, token: review.token })
    const preview = await call('ops/preview', { action: 'run', definition: {
      name: '机房时间核对', kind: 'command', command: 'clock', nodes: [id], batches: [1], threshold: 1,
    } })
    const { token } = await call('ops/review', { id: preview.id })
    const { runId } = await call('ops/apply', { id: preview.id, token })
    const latest = await waitFor(inbox, v => v.items.some(item => item.target === runId))
    assert.equal(latest.unread, 4)
    assert.equal(JSON.stringify(latest).includes('/usr/bin/date'), false)
    const task = latest.items.find(v => v.target === runId)
    assert.equal(task.kind, 'success')
    const otherReads = []
    function record(request) {
      const path = new URL(request.url()).pathname
      if (path.startsWith('/api/v1/notifications/') && !path.startsWith('/api/v1/notifications/inbox')) otherReads.push(path)
    }
    page.on('request', record)
    await page.goto(url + '/console/notifications')
    await text(page, '4 条未读 · 共 4 条').waitFor()
    page.off('request', record)
    assert.deepEqual(otherReads, [])
    await text(page, '挂载容量恢复').waitFor()
    assert.equal(await text(page, '挂载容量告警').count(), 2)
    await noOverflow(page)
    await choose(page, '消息级别', '警告')
    await page.getByText(/筛选后有 2 条/).waitFor()
    await button(page, '本页标为已读').click()
    await text(page, '2 条未读 · 共 4 条').waitFor()
    assert.equal((await api(guest, url, 'notifications/inbox', {})).unread, 3)
    await choose(page, '阅读状态', '未读')
    await text(page, '暂无匹配的站内消息').waitFor()
    assert.equal(await button(page, '本页标为已读').count(), 0)
    assert.equal(await page.getByText(/筛选后有 0 条/).count(), 0)
    await choose(page, '消息级别', '全部级别')
    await choose(page, '消息来源', '运维任务')
    await text(page, '运维任务成功').waitFor()
    await page.getByRole('link', { name: '查看任务' }).click()
    await page.waitForURL('**/console/ops?run=' + runId)
    await text(page, '已完成 1 / 1 台').waitFor()
    await page.goto(url + '/console/notifications')
    await text(page, '1 条未读 · 共 4 条').waitFor()
    await button(page, '站内订阅').click()
    await choose(page, '订阅级别', '警告及故障')
    await text(page, '0 条未读 · 共 2 条').waitFor()
    await check(page, '挂载容量').click()
    await text(page, '0 条未读 · 共 0 条').waitFor()
    assert.equal(await check(page, '挂载容量').isChecked(), false)
    await page.goto('about:blank')
    await call('logout', {})
    await call('login', { space: 'east', handle: user.handle, password: user.password })
    await page.goto(url + '/console/notifications')
    await text(page, '0 条未读 · 共 0 条').waitFor()
    await button(page, '站内订阅').click()
    await check(page, '挂载容量').click()
    await text(page, '0 条未读 · 共 2 条').waitFor()
    assert.equal(await check(page, '挂载容量').isChecked(), true)
    await choose(page, '订阅级别', '全部级别')
    await text(page, '1 条未读 · 共 4 条').waitFor()
    await noOverflow(page)
    // Delay delivery of a real, authorized response until the role change
    // has already replaced the view. It must never repopulate the old list.
    const pending = Promise.withResolvers()
    const release = Promise.withResolvers()
    const done = Promise.withResolvers()
    await page.route('**/api/v1/notifications/inbox', async route => {
      try {
        const response = await route.fetch()
        pending.resolve(await response.json())
        await release.promise
        await route.fulfill({ response })
        done.resolve()
      } catch (err) { pending.reject(err); done.reject(err) }
    }, { times: 1 })
    try {
      await button(page, '刷新消息').click()
      assert.equal((await pending.promise).total, 4)
      await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
      await text(page, '1 条未读 · 共 3 条').waitFor()
    } finally { release.resolve() }
    await done.promise
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    assert.equal(await text(page, '机房时间核对').count(), 0)
    await call('notifications/inbox/read', { ids: [task.id], query: {} }, 403)
    await page.getByRole('link', { name: '查看监控' }).first().click()
    await page.waitForURL('**/console/servers?*')
    assert.equal(new URL(page.url()).searchParams.get('server'), id)
    assert.equal(new URL(page.url()).searchParams.get('tab'), 'metrics')
    await button(page, '立即采集').waitFor()
    assert.equal((await host.control()).commands, 1)
    assert.deepEqual(errors, [])
    console.log('Inbox, independent subscriptions, mount changes, run receipt, links and grant withdrawal passed')
  }, ['services', 'logs', 'ops', 'notifications'])
}

if (import.meta.main) {
  const browser = await launch()
  try { await checkInbox(browser) } finally { await browser.close() }
}
