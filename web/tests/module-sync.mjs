// Real loopback sessions share only the installation. No SMTP server is needed.
import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, assign, button, enable, field, member, noOverflow, text } from './live.mjs'

const browser = await launch()
const errors = []
const nav = page => page.getByRole('navigation', { name: '功能导航' })
const mail = scope => scope.getByRole('link', { name: '通知中心', exact: true })
const channel = page => nav(page).getByRole('link', { name: '发信通道', exact: true })
const group = page => page.getByRole('group', { name: 'notifications', exact: true })
const visit = (page, url, path) => page.goto(url + '/console/' + path)
async function root(page, url, runtime) {
  const file = join(runtime.root, 'db', 'initial-root-password.txt')
  const password = readFileSync(file, 'utf8').trim()
  unlinkSync(file)
  await api(page, url, 'login', { space: 'default', handle: 'root', password })
  await api(page, url, 'me/password/skip', {})
}

// Delay delivery, not authorization. The host must finish its real read
// before we change state and let a newer response reach the browser first.
async function delayRead(page, path, start) {
  const ready = Promise.withResolvers()
  const release = Promise.withResolvers()
  const pending = page.waitForRequest(path)
  await page.route(path, async route => {
    const response = route.fetch()
    ready.resolve(response)
    await release.promise
    await route.fulfill({ response: await response })
  }, { times: 1 })
  await start()
  await pending
  assert.equal((await ready.promise).status(), 200)
  return async () => {
    const late = page.waitForResponse(path)
    release.resolve()
    await (await late).finished()
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  }
}

try {
  await withHost('dist-complete', async (url, _, runtime) => {
    const context = await browser.newContext({ viewport: { width: 1280, height: 900 } })
    const admin = await context.newPage()
    const home = await context.newPage()
    const mine = await context.newPage()
    const draft = await context.newPage()
    const review = await context.newPage()
    const reader = await browser.newPage({ viewport: { width: 320, height: 840 } })
    const outsider = await browser.newPage()
    for (const page of [admin, home, mine, draft, review, reader, outsider]) {
      page.setDefaultTimeout(15000)
      page.on('pageerror', error => errors.push(error.name))
    }
    await root(admin, url, runtime)
    await enable(admin, url, 'vault', 'notifications')
    const user = await member(admin, reader, url, 'receiver', '仅收件', 'default')
    await assign(admin, url, user.id, '接收通知', ['notifications.receive'])
    await member(admin, outsider, url, 'ordinary', '未分配收件权', 'default')
    const stop = await api(admin, url, 'modules/notifications/preview', { enable: false })
    await api(admin, url, 'modules/apply', { token: stop.token })
    const baseline = (await api(admin, url, 'modules')).filter(v => v.state === 'enabled').length
    const calls = []
    for (const page of [reader, outsider]) page.on('request', req => {
      const path = new URL(req.url()).pathname
      if (path === '/api/v1/modules' || path.startsWith('/api/v1/notifications/')) calls.push({ page, path })
    })
    // The initiating tab must recheck immediately even without an SSE echo.
    // All other tabs use the host's real session stream.
    await admin.route('**/api/v1/me/events', route => route.fulfill({ status: 204 }))
    await visit(admin, url, 'modules')
    await field(admin, '查找模块').fill('SMTP')
    await button(group(admin), '查看自检').click()
    await field(nav(admin), '查找菜单').fill('SMTP')
    await text(nav(admin), '没有匹配的功能').waitFor()
    await visit(home, url, 'home')
    const count = n => home.getByRole('region', { name: '已启用模块' }).getByText(new RegExp('^' + n + '\\s*个$')).waitFor()
    await count(baseline)
    await visit(mine, url, 'capabilities')
    const permission = id => text(mine, id).first()
    await permission('platform.modules').waitFor({ state: 'attached' })
    assert.equal(await permission('notifications.receive').count(), 0)
    await visit(draft, url, 'vault')
    await button(draft, '新建凭据').click()
    await field(draft, '凭据名称').fill('保留独立草稿')
    for (const page of [reader, outsider]) {
      await visit(page, url, 'notifications')
      await text(page, '没有访问权限').waitFor()
    }
    assert.equal(calls.length, 0)

    async function toggle(on) {
      const action = on ? '启用' : '停用'
      await button(group(admin), '预检' + action).click()
      const dialog = admin.getByRole('dialog')
      await dialog.getByText(/影响所有空间/).waitFor()
      await button(dialog, '确认' + action).click()
      await text(group(admin), '已' + action).waitFor()
      await mail(group(admin)).waitFor({ state: on ? 'visible' : 'detached' })
      await channel(admin).waitFor({ state: on ? 'visible' : 'detached' })
      await button(admin, '账号菜单').click()
      await admin.getByRole('menuitem', { name: '我的权限' }).waitFor()
      assert.equal(await admin.getByRole('menuitem', { name: '我的邮箱' }).count(), Number(on))
      await admin.keyboard.press('Escape')
      await count(baseline + Number(on))
      await permission('notifications.receive').waitFor({ state: on ? 'attached' : 'detached' })
      await permission('platform.modules').waitFor({ state: 'attached' })
      assert.equal(await permission('notifications.manage').count(), Number(on))
      if (on) {
        await text(reader, '邮件通道尚未就绪，请联系管理员。').waitFor()
        assert.equal(await button(reader, '配置 SMTP').count(), 0)
      } else await reader.getByText(/当前入口已关闭/).waitFor()
      await text(outsider, '没有访问权限').waitFor()
      assert.equal(await field(draft, '凭据名称').inputValue(), '保留独立草稿')
      assert.ok(calls.every(v => v.page === reader && v.path !== '/api/v1/modules'))
      await noOverflow(reader)
    }
    // A late ready event must suspend an open confirmation during the read,
    // then restore it if no module has changed. A real change in a second
    // tab must invalidate the original plan instead.
    const ready = Promise.withResolvers()
    await review.route('**/api/v1/me/events', async route => { await ready.promise; await route.continue() }, { times: 1 })
    await visit(review, url, 'modules?module=notifications&view=detail')
    await button(group(review), '预检启用').click()
    const dialog = review.getByRole('dialog')
    const confirm = button(dialog, '确认启用')
    await confirm.waitFor()
    const finish = await delayRead(review, '**/api/v1/modules', () => ready.resolve())
    try {
      assert.ok(await confirm.isDisabled())
    } finally { await finish() }
    await text(group(review), '已停用').waitFor()
    assert.ok(await confirm.isEnabled())
    await toggle(true)
    await dialog.getByText(/模块状态或依赖已变更/).waitFor()
    assert.ok(await confirm.isDisabled())
    await button(dialog, '取消').click()
    await review.close()
    const oldIdentity = await delayRead(mine, '**/api/v1/me', () => button(mine, '刷新权限').click())
    const oldCount = await delayRead(home, '**/api/v1/modules', () => button(home, '刷新模块状态').click())
    const oldMail = await delayRead(reader, '**/api/v1/notifications/email', () => button(reader, '刷新状态').click())
    await toggle(false)
    const stopped = calls.length
    await Promise.all([oldIdentity(), oldCount(), oldMail()])
    await count(baseline)
    assert.equal(await permission('notifications.receive').count(), 0)
    assert.equal(await text(reader, '我的收件邮箱').count(), 0)
    await api(reader, url, 'notifications/email', undefined, 404)
    await visit(reader, url, 'notifications')
    await text(reader, '没有访问权限').waitFor()
    await reader.getByText(/此页面在当前空间不可用/).waitFor()
    assert.equal(calls.length, stopped)
    await toggle(true)
    await api(outsider, url, 'notifications/email', undefined, 403)
    // A failed account check must block access until a successful retry.
    await admin.route('**/api/v1/me', route => route.abort('connectionreset'), { times: 1 })
    await button(admin, '刷新').click()
    await button(admin, '重试连接').waitFor()
    assert.equal(await channel(admin).count(), 0)
    await button(admin, '重试连接').click()
    await mail(group(admin)).waitFor()
    assert.equal(await field(admin, '查找模块').inputValue(), 'SMTP')
    await context.close()
    await reader.close()
    await outsider.close()
    console.log('Module changes, menu, self-check, permissions, dashboard, delayed reads and unrelated draft passed')
  }, undefined, 'complete')

  // Access to readings keeps both views open when notices disappear.
  // Hold one older aggregate result until the narrower view has loaded.
  await withHost('dist-complete', async (url, _, runtime) => {
    const context = await browser.newContext()
    context.setDefaultTimeout(12000)
    const admin = await context.newPage()
    const list = await context.newPage()
    const home = await context.newPage()
    const reads = new Map([[list, 0], [home, 0]])
    for (const page of reads.keys()) {
      page.on('pageerror', error => errors.push(error.name))
      page.on('request', req => {
        if (req.url() === url + '/api/v1/devices/overview') reads.set(page, reads.get(page) + 1)
      })
    }
    await root(admin, url, runtime)
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'telemetry', 'events', 'notices')
    const type = await api(admin, url, 'nodes/types/publish', {
      definition: { name: '室温', kind: 'device', schema: { actions: [], events: [],
        properties: [{ key: 'temperature', type: 'number', unit: '℃', freshSeconds: 120 }] } },
    })
    const node = await api(admin, url, 'nodes/save', {
      change: { action: 'create', name: '走廊', typeId: type.id, version: 1, endpoints: [] },
    })
    const unread = list.getByRole('button', { name: /未读告警与恢复/ })
    const metric = home.getByRole('region', { name: '在线设备' })
    await visit(list, url, 'device-overview')
    await unread.waitFor()
    await visit(home, url, 'home')
    await metric.getByText(/未读/).waitFor()
    const release = await delayRead(list, '**/api/v1/devices/overview', () => button(list, '刷新总览').click())
    try {
      const stop = await api(admin, url, 'modules/notices/preview', { enable: false })
      assert.ok(stop.token)
      await api(admin, url, 'modules/apply', { token: stop.token })
      await list.getByRole('button', { name: /读数过期/ }).waitFor()
      await metric.getByText(/未读/).waitFor({ state: 'hidden' })
      await metric.getByText(/读数过期/).waitFor()
    } finally { await release() }
    assert.equal(await unread.count(), 0)
    assert.equal(await metric.getByText(/未读/).count(), 0)
    assert.ok(!(await api(admin, url, 'devices/overview', {})).inbox)
    await enable(admin, url, 'notices')
    await unread.waitFor()
    await metric.getByText(/未读/).waitFor()
    assert.deepEqual([...reads.values()], [4, 3], 'initial read, one manual refresh and two source changes')
    await list.close()
    await home.close()
    const off = await api(admin, url, 'modules/notices/preview', { enable: false })
    await api(admin, url, 'modules/apply', { token: off.token })
    const target = { nodeId: node.id, nodeRevision: node.revision, enabled: true }
    await api(admin, url, 'events/window', { ...target, key: 'temperature', above: 30, below: 28, seconds: 60 })
    await api(admin, url, 'events/follow', { ...target, field: 'property.temperature' })
    await admin.setViewportSize({ width: 320, height: 840 })
    await visit(admin, url, 'modules')
    const events = admin.getByRole('group', { name: 'events', exact: true })
    await button(events, '查看自检').click()
    await button(events, '预检停用').click()
    const dialog = admin.getByRole('dialog', { name: '变更影响预览' })
    await text(dialog, '告警窗口 · 1').waitFor()
    await text(dialog, '订阅 · 1').waitFor()
    await noOverflow(admin)
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    const current = () => api(admin, url, 'events/board', { id: node.id })
    const active = await current()
    assert.ok(active.windows[0].policy.enabled && active.follows[0].enabled)
    await button(events, '预检停用').click()
    await button(dialog, '确认停用').click()
    await button(events, '预检启用').click()
    await button(dialog, '确认启用').click()
    await button(events, '预检停用').waitFor()
    const paused = await current()
    assert.ok(!paused.windows[0].policy.enabled && !paused.follows[0].enabled)
    await events.getByRole('link', { name: '核对待恢复配置' }).click()
    await button(admin, '核对恢复告警窗口').click()
    const review = admin.getByRole('dialog')
    await text(review, node.id).waitFor()
    await noOverflow(admin)
    await button(review, '确认恢复').click()
    await button(admin, '核对恢复告警窗口').waitFor({ state: 'detached' })
    const partial = await current()
    assert.ok(partial.windows[0].policy.enabled && !partial.follows[0].enabled)
    await admin.reload()
    await button(admin, '核对恢复我的订阅').click()
    await button(review, '确认恢复').click()
    await text(admin, '当前没有可见的待恢复项。').waitFor()
    assert.ok((await current()).follows[0].enabled)
    await noOverflow(admin)
    await context.close()
    console.log('Device list and dashboard dropped stale notices and restored only readable totals')
  }, undefined, 'complete')

  // The core console with the notes fixture has a real outstanding operation
  // and receipt path. Finishing the drain does not change /me permissions.
  await withHost('dist', async (url, _, runtime) => {
    const page = await browser.newPage()
    page.on('pageerror', error => errors.push(error.name))
    await root(page, url, runtime)
    await enable(page, url, 'notes')
    const { id } = await api(page, url, 'modules/notes/operations', {})
    await visit(page, url, 'modules')
    const notes = page.getByRole('group', { name: 'notes', exact: true })
    await button(notes, '查看自检').click()
    const details = notes.getByRole('region', { name: '模块详情' })
    await text(details, '启停影响所有空间').waitFor()
    await button(details, '预检停用').click()
    await text(page.getByRole('dialog'), '所有空间在途').waitFor()
    await button(page, '确认停用').click()
    await text(notes, '排空中').waitFor()
    await details.getByText(/排空期间无法再次启停/).waitFor()
    assert.equal(await notes.getByRole('button', { name: /预检/ }).count(), 0)
    assert.ok(!(await api(page, url, 'me')).permissions.includes('notes.read'))
    await api(page, url, 'modules/notes/operations', {}, 404)
    await api(page, url, 'modules/notes/receipts', { id })
    await text(notes, '已停用').waitFor()
    await button(notes, '预检启用').waitFor()
    await field(page, '查找模块').fill('SMTP')
    await text(page, '未安装').waitFor()
    assert.equal(await group(page).count(), 0)
    await field(nav(page), '查找菜单').fill('SMTP')
    await text(nav(page), '没有匹配的功能').waitFor()
    await visit(page, url, 'notifications')
    await text(page, '没有访问权限').waitFor()
    await api(page, url, 'notifications/email', undefined, 404)
    console.log('Drain completion and uninstalled notification module passed')
  }, undefined, 'lab_full')
  assert.deepEqual(errors, [])
} finally { await browser.close() }
