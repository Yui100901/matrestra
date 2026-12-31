import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { pauseResponse, resumeResponse } from './authorization-checks.mjs'
import { observeSpaces, switchAfterCheck } from './space-picker.mjs'
import { api, apply, field, settledDialog, verify } from './live.mjs'
import { memberSaves } from './member-saves.mjs'
import { launch, withHost } from './runtime.mjs'
import { sessionSources } from './session-sources.mjs'

const password = () => randomBytes(18).toString('hex')
const button = (p, name) => p.getByRole('button', { name, exact: true })
const text = (p, value) => p.getByText(value, { exact: true })
const link = (p, name) => p.getByRole('link', { name, exact: true })
const fill = (p, label, value) => p.getByLabel(label, { exact: true }).fill(value)
const heading = (p, name) => p.getByRole('heading', { name, exact: true }).waitFor()
async function noOverflow(p) {
  assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
}
async function login(p, handle, secret) {
  await heading(p, '登录')
  await fill(p, '空间标识', 'east')
  await fill(p, '账号', handle)
  await fill(p, '密码', secret)
  await button(p, '登录空间').click()
}

// Count writes and factor lookups without retaining any password, code or ticket.
function observeRequests(page) {
  const calls = []
  const record = request => {
    const path = new URL(request.url()).pathname
    // The detail page also re-reads this member's effective permissions on
    // directory changes. Keep the command trace specific to mutations.
    if (path === '/api/v1/iam/effective-permissions/preview') return
    if (request.method() === 'POST' || path === '/api/v1/me/authenticator') {
      calls.push([path, Object.keys(request.postDataJSON() ?? {}).sort()])
    }
  }
  page.on('request', record)
  return () => {
    page.off('request', record)
    return calls
  }
}

async function checkSessionRevocation(person, other, url) {
  const sessions = () => api(person, url, 'me/sessions')
  const before = await sessions()
  assert.equal(before.length, 2)
  const current = before.find(item => item.current)
  const target = before.find(item => !item.current)
  assert.ok(current && target && target.id !== current.id)
  const open = async () => {
    await button(person, '撤销').click()
    const dialog = await settledDialog(person, { name: '撤销登录会话', exact: true })
    await text(dialog, '该会话将立即失效').waitFor()
    await noOverflow(person)
    return dialog
  }
  const cancelled = observeRequests(person)
  const first = await open()
  await button(first, '取消').click()
  await first.waitFor({ state: 'hidden' })
  assert.deepEqual(cancelled(), [])
  assert.equal((await api(other, url, 'me')).member.handle, 'reader')

  // Check the response separately from the list so that a missed click,
  // a rejected command and a stale render fail at different assertions.
  const submitted = observeRequests(person)
  const second = await open()
  const [reply] = await Promise.all([
    person.waitForResponse(url + '/api/v1/me/sessions/revoke'),
    button(second, '确认撤销').click(),
  ])
  assert.equal(reply.status(), 200)
  assert.ok(reply.request().postDataJSON().id === target.id, 'must revoke exactly the selected session')
  await second.waitFor({ state: 'hidden' })
  await button(person, '撤销').waitFor({ state: 'hidden' })
  assert.deepEqual(submitted(), [['/api/v1/me/sessions/revoke', ['id']]])
  await api(other, url, 'me', undefined, 401)
  await text(person, '当前会话').waitFor()
  const after = await sessions()
  assert.equal(after.length, 1)
  assert.ok(after[0].current && after[0].id === current.id)
}

// Hold just the enable notification. Its inventory refresh can otherwise
// disable the next confirmation between pointer down and pointer up.
async function observeActivation(page) {
  await page.addInitScript(() => {
    const on = EventSource.prototype.addEventListener
    EventSource.prototype.addEventListener = function (type, callback, ...args) {
      if (type !== 'modules' || !this.url.endsWith('/me/events')) return on.call(this, type, callback, ...args)
      on.call(this, 'ready', () => { window.moduleConnection = true }, { once: true })
      return on.call(this, type, event => {
        if (!window.holdActivation) return callback.call(this, event)
        window.holdActivation = false
        window.releaseActivation = () => callback.call(this, event)
      }, ...args)
    }
  })
}

const browser = await launch()
try {
  await withHost('dist', async (url, code) => {
    const errors = []
    const owner = password()
    const temporary = password()
    const replacement = password()
    async function view(width) {
      const page = await browser.newPage({ viewport: { width, height: 860 } })
      page.setDefaultTimeout(15000)
      page.on('pageerror', e => errors.push(e.message))
      return page
    }
    const admin = await view(320)
    await observeActivation(admin)
    await admin.goto(url)
    await heading(admin, '初始化管理员')
    await noOverflow(admin)
    await fill(admin, '一次性引导码', code)
    await fill(admin, '空间标识', 'east')
    await fill(admin, '空间名称', '东侧空间')
    await fill(admin, '账号', 'owner')
    await fill(admin, '姓名', '合成管理人员')
    await fill(admin, '密码', owner)
    await button(admin, '创建管理员').click()
    await text(admin, '请明确选择是否授予业务权限').waitFor()
    await admin.getByRole('radio', { name: '暂不授予' }).check()
    await button(admin, '创建管理员').click()
    await login(admin, 'owner', owner)
    await heading(admin, '工作台')
    await text(admin, '常用入口').waitFor()
    assert.equal(await text(admin, '设备观测').count(), 0)
    await noOverflow(admin)
    await button(admin, '打开导航').click()
    const menu = admin.getByLabel('查找菜单', { exact: true }).filter({ visible: true })
    await menu.fill('不存在的菜单')
    await text(admin, '没有匹配的功能').first().waitFor({ state: 'attached' })
    await menu.fill('个人安全')
    await menu.press('Enter')
    await heading(admin, '个人安全')
    await admin.getByRole('dialog', { name: 'Matrestra' }).waitFor({ state: 'hidden' })
    assert.equal(await admin.evaluate(() => document.cookie + JSON.stringify(localStorage) + JSON.stringify(sessionStorage)), '{}{}')
    const session = (await admin.context().cookies()).find(c => c.name === 'matrestra_session')
    assert.ok(session?.httpOnly && session.sameSite === 'Strict')
    console.log('One-time setup, explicit grants and secure cookie passed')
    await sessionSources(browser, admin, url, owner)

    await admin.setViewportSize({ width: 1366, height: 900 })
    await link(admin, '工作台').click()
    await button(admin.getByRole('region', { name: '最近访问' }), '个人安全').waitFor()
    await menu.fill('modules')
    assert.equal(await link(admin, '成员与空间').count(), 0)
    await link(admin, '模块管理').click()
    await heading(admin, '模块管理')
    const notes = admin.getByRole('group', { name: 'notes' })
    const reports = admin.getByRole('group', { name: 'reports' })
    await button(reports, '查看自检').waitFor()
    assert.equal(await admin.getByRole('button', { name: /^预检(启用|停用)$/ }).count(), 0)
    await button(reports, '查看自检').click()
    assert.equal(await admin.getByRole('button', { name: /^预检(启用|停用)$/ }).count(), 1)
    await button(reports, '预检启用').click()
    await text(admin, '阻塞项 · notes').waitFor()
    await admin.getByRole('dialog').getByText(/启用影响所有空间/).waitFor()
    await admin.getByRole('dialog').getByText(/请先启用依赖模块/).waitFor()
    assert.ok(await button(admin, '确认启用').isDisabled())
    await button(admin, '取消').click()
    await button(notes, '查看自检').click()
    const details = notes.getByRole('region', { name: '模块详情' })
    await text(details, '启停影响所有空间').waitFor()
    await admin.route('**/api/v1/modules/notes/preview', async route => {
      const plan = await (await route.fetch()).json()
      await route.fulfill({ json: { ...plan, expiresAt: Date.now() - 1000 } })
    }, { times: 1 })
    await button(details, '预检启用').click()
    await text(admin, '预览已过期，请取消后重新预检。').waitFor()
    assert.ok(await button(admin, '确认启用').isDisabled())
    await button(admin, '取消').click()
    await button(details, '预检启用').click()
    await text(admin.getByRole('dialog'), '所有空间在途').waitFor()
    await button(admin, '取消').click()
    await text(notes, '已停用').waitFor()
    await button(details, '预检启用').click()
    await admin.waitForFunction(() => window.moduleConnection)
    await admin.evaluate(() => { window.holdActivation = true })
    await button(admin, '确认启用').click()
    await text(notes, '已启用').waitFor()
    await button(details, '预检停用').click()
    const stop = await settledDialog(admin, { name: '变更影响预览' })
    await stop.getByText(/停用影响所有空间.*保留已有数据/).waitFor()
    const confirmStop = button(stop, '确认停用')
    await admin.waitForFunction(() => !!window.releaseActivation)
    await pauseResponse(admin, '/api/v1/modules')
    await admin.evaluate(() => window.releaseActivation())
    await admin.waitForFunction(() => !!window.finishInspection)
    await text(stop, '正在重新核对模块状态…').waitFor()
    assert.ok(await confirmStop.isDisabled())
    await resumeResponse(admin)
    const [stopped] = await Promise.all([
      admin.waitForResponse(url + '/api/v1/modules/apply'),
      confirmStop.click(),
    ])
    assert.equal(stopped.status(), 200)
    assert.equal((await stopped.json()).state, 'disabled')
    await text(notes, '已停用').waitFor()
    console.log('Live module dependency and change confirmation passed')
    const addCalls = observeRequests(admin)

    await link(admin, '成员与空间').click()
    await button(admin, '添加成员').click()
    const dialog = admin.getByRole('dialog')
    await fill(dialog, '账号', 'reader')
    await fill(dialog, '显示名称', '合成协作成员')
    await fill(dialog, '临时密码', temporary)
    assert.equal(await dialog.locator('[autocomplete=current-password], [autocomplete=one-time-code]').count(), 0)
    await button(dialog, '添加').click()
    await text(admin, '合成协作成员').waitFor()
    assert.equal(new URL(admin.url()).pathname, '/console/members')
    assert.deepEqual(addCalls(), [['/api/v1/iam/members', ['displayName', 'handle', 'initialPassword', 'kind']]])
    const person = await view(390)
    await person.goto(url)
    await login(person, 'reader', temporary)
    await heading(person, '首次登录，请修改密码')
    assert.equal(await button(person, '跳过并进入工作台').count(), 0)
    assert.equal(await link(person, '工作台').count(), 0)
    await noOverflow(person)
    const invalidCalls = observeRequests(person)
    await fill(person, '当前密码', temporary)
    await fill(person, '新密码', temporary)
    await fill(person, '再次输入新密码', temporary)
    await button(person, '更新密码并退出').click()
    await text(person, '新密码不能与原密码相同').waitFor()
    await fill(person, '新密码', replacement)
    await button(person, '更新密码并退出').click()
    await text(person, '两次输入的密码不一致').waitFor()
    assert.deepEqual(invalidCalls(), [])
    const changeCalls = observeRequests(person)
    await fill(person, '再次输入新密码', replacement)
    await button(person, '更新密码并退出').click()
    await heading(person, '登录')
    assert.deepEqual(changeCalls(), [['/api/v1/me/password', ['current', 'next']]])
    await login(person, 'reader', replacement)
    await heading(person, '工作台')
    assert.equal(await text(person, '成员管理').count(), 0)
    await person.goto(url + '/console/members')
    await text(person, '没有访问权限').waitFor()
    assert.equal(await person.getByText('合成管理人员').count(), 0)
    const other = await view(390)
    await api(other, url, 'login', { space: 'east', handle: 'reader', password: replacement })
    await person.goto(url + '/console/security')
    await text(person, '当前会话').waitFor()
    await button(person, '绑定验证器').waitFor()
    await checkSessionRevocation(person, other, url)
    await other.close()
    await person.getByText(/当前设备 · /).waitFor()
    assert.equal(await person.getByText(/Mozilla\/|WebKit\//).count(), 0)
    await noOverflow(person)
    await admin.setViewportSize({ width: 390, height: 844 })
    const selected = admin.getByRole('group', { name: 'reader', exact: true })
    await link(selected, '查看成员').click()
    await heading(admin, '成员详情')
    await button(selected, '修改显示名称').click()
    await settledDialog(admin)
    await fill(dialog, '新名称', '刘同学')
    await button(dialog, '保存名称').click()
    await text(selected, '刘同学').waitFor()
    const preview = ['/api/v1/iam/members/password/preview', ['id', 'revision']]
    const resetCalls = observeRequests(admin)
    const memberId = new URL(admin.url()).searchParams.get('member')
    assert.ok(memberId)
    async function checkTarget() {
      for (const label of ['东侧空间 · east', '刘同学', 'reader', memberId]) await text(dialog, label).waitFor()
      await noOverflow(admin)
    }
    // The directory can become stale after it is displayed. Hold the
    // preflight and then return a conflict without ever seeing a secret.
    const gate = Promise.withResolvers()
    await admin.route('**' + preview[0], async route => {
      await gate.promise
      await route.fulfill({ status: 409, json: { code: 'conflict' } })
    }, { times: 1 })
    await button(selected, '重置密码').click()
    await text(dialog, '正在核对当前权限和成员状态…').waitFor()
    await checkTarget()
    assert.ok(await button(dialog, '重新核对').isDisabled())
    assert.equal(await dialog.locator('input').count(), 0)
    gate.resolve()
    await text(dialog, '标识已占用或内容已被修改，请重新核对').waitFor()
    assert.equal(await dialog.locator('input').count(), 0)
    await button(dialog, '重新核对').click()
    await verify(admin, owner)
    await checkTarget()
    const cancelled = await field(dialog, '一次性临时密码').inputValue()
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    assert.equal((await api(person, url, 'me')).member.handle, 'reader')
    await button(selected, '重置密码').click()
    await settledDialog(admin)
    const recovery = await field(dialog, '一次性临时密码').inputValue()
    assert.equal(recovery.length, 32)
    assert.ok(recovery !== cancelled)
    assert.ok(!(await field(dialog, '当前登录密码').inputValue()))
    await noOverflow(admin)
    await apply(admin, owner)
    await heading(person, '登录')
    const review = ['/api/v1/iam/members/password/review', ['change', 'proof']]
    assert.deepEqual(resetCalls(), [
      preview, preview, ['/api/v1/me/authenticator', []], review, ['/api/v1/me/confirmations/cancel', ['token']],
      preview, ['/api/v1/me/authenticator', []], review, ['/api/v1/iam/members/password/apply', ['change', 'token']],
    ])
    assert.equal((await admin.content()).includes(recovery), false)
    assert.equal(await admin.evaluate(() => JSON.stringify(localStorage) + JSON.stringify(sessionStorage)), '{}{}')
    await text(admin, '待改密').waitFor()
    assert.equal(await link(selected, '试算此成员').count(), 0)
    await login(person, 'reader', recovery)
    await heading(person, '首次登录，请修改密码')
    const renewed = password()
    await fill(person, '当前密码', recovery)
    await fill(person, '新密码', renewed)
    await fill(person, '再次输入新密码', renewed)
    await button(person, '更新密码并退出').click()
    await login(person, 'reader', renewed)
    await text(person, '当前会话').waitFor()
    await admin.setViewportSize({ width: 1366, height: 900 })
    // The password change invalidates the old directory snapshot. Act
    // on the new member details, after the other session sees the update.
    await text(admin, '已启用').waitFor()
    await link(selected, '试算此成员').waitFor()
    const statusCalls = observeRequests(admin)
    await button(selected, '禁用').click()
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    assert.equal((await api(person, url, 'me')).member.handle, 'reader')
    await button(selected, '禁用').click()
    await button(dialog, '确认禁用').click()
    await heading(person, '登录')
    assert.deepEqual(statusCalls(), [['/api/v1/iam/members/status', ['enabled', 'id', 'revision']]])
    console.log('Temporary password rotation, direct denial and live revocation passed')

    await link(admin, '空间管理').click()
    const east = admin.getByRole('group', { name: 'east', exact: true })
    await button(east, '重命名').click()
    await settledDialog(admin)
    await fill(dialog, '新名称', '东区办公室')
    await button(dialog, '保存名称').click()
    await text(east, '东区办公室').waitFor()
    const top = admin.locator('header')
    await text(top, '东区办公室 · east').waitFor()
    await observeSpaces(admin)
    await admin.reload()
    await admin.waitForFunction(() => window.spaceConnection)
    await admin.evaluate(() => { window.holdSpaces = true })
    await text(east, '东区办公室').waitFor()
    await text(top, '东区办公室 · east').waitFor()
    await button(admin, '新建空间').click()
    await settledDialog(admin)
    const create = button(dialog, '创建空间')
    const enabled = create.and(admin.locator(':enabled'))
    const disabled = create.and(admin.locator(':disabled'))
    const spaceCalls = observeRequests(admin)
    assert.ok(await create.isDisabled())
    await fill(admin, '空间标识', 'west')
    await fill(admin, '空间名称', '   ')
    assert.ok(await create.isDisabled())
    // The watched fields and the modal footer can commit in separate renders.
    // Start each invalid edit from an enabled button to rule out stale reads.
    await fill(admin, '空间名称', '西侧空间')
    await enabled.waitFor()
    await fill(admin, '空间标识', 'w')
    await disabled.waitFor()
    await fill(admin, '空间标识', 'west')
    await enabled.waitFor()
    await fill(admin, '空间名称', '   ')
    await disabled.waitFor()
    await fill(admin, '空间名称', '西侧空间')
    await enabled.waitFor()
    assert.ok(await create.isEnabled())
    await create.click()
    const box = admin.getByRole('combobox', { name: '切换空间' })
    await box.waitFor()
    assert.equal(new URL(admin.url()).pathname, '/console/spaces')
    assert.deepEqual(spaceCalls(), [['/api/v1/spaces', ['name', 'slug']]])
    await text(top, '东区办公室 · east').waitFor()
    await switchAfterCheck(admin, url, box)
    await heading(admin, '工作台')
    await text(top, '西侧空间 · west').waitFor()
    assert.equal(await admin.getByRole('region', { name: '最近访问' }).count(), 0)
    await button(admin, '账号菜单').click()
    await admin.getByRole('menuitem', { name: '个人安全', exact: true }).click()
    await heading(admin, '个人安全')
    await text(admin, '合成管理人员 · owner / west').waitFor()
    assert.equal(await link(admin, '模块管理').count(), 0)
    await link(admin, '成员与空间').click()
    await text(admin, '成员列表 · 1').waitFor()
    assert.equal(await admin.getByText('合成协作成员').count(), 0)
    const current = (await admin.context().cookies()).find(c => c.name === 'matrestra_session')
    assert.ok(current && current.value !== session.value)
    await button(admin, '退出').click()
    await heading(admin, '登录')
    assert.ok(!(await admin.context().cookies()).some(c => c.name === 'matrestra_session'))
    assert.deepEqual(errors, [])
    await admin.close()
    await person.close()
    console.log('Space switch, cache isolation, rotated cookie and logout passed')
  }, run => run('setup-code'), 'lab_full')
  await memberSaves(browser)
} finally {
  await browser.close()
}
