// Isolated browser contexts use actual HttpOnly cookies. The fixture never
// returns secrets through the page DOM or logs raw responses on failure.
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'

export const secret = () => randomBytes(24).toString('base64url')
export const button = (page, name) => page.getByRole('button', { name, exact: true })
export const text = (page, value) => page.getByText(value, { exact: true })
export const identifier = (page, value) => page.locator('code[title]').and(page.getByTitle(value, { exact: true }))

// Count writes in the page. Keep copied IDs and summaries out of assertion logs.
export async function verifyCopy(page, label, value, scope = page) {
  const result = await page.evaluateHandle(expected => {
    const check = { writes: 0, matches: false }
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async text => {
        check.writes++
        check.matches = text === expected
      } },
    })
    return check
  }, value)
  try {
    await button(scope, label).click()
    const { writes, matches } = await result.jsonValue()
    assert.equal(writes, 1, label + ' 写入次数为 ' + writes)
    assert.ok(matches, label + ' 内容与所选对象不符')
  } finally {
    await result.dispose()
    await page.evaluate(() => { delete navigator.clipboard })
  }
}

export const check = (page, name) => page.getByRole('checkbox', { name, exact: true })
export const box = (page, name) => page.getByRole('combobox', { name, exact: true })
export const field = (page, name) => page.getByLabel(name, { exact: true })

export async function settledMenu(page, select, name) {
  // Node and resource can have identical labels while the previous list is closing.
  const list = await select.getAttribute('aria-controls')
  assert.ok(list, name + ' must have an open list')
  const menu = page.locator('.ant-select-dropdown:visible').filter({ has: page.locator('[id=' + JSON.stringify(list) + ']') })
  // A portal is already :visible while parked offscreen, and again before
  // its opening animation starts. Wait for the field and popup to align.
  await page.waitForFunction(id => {
    const field = document.querySelector('[aria-controls="' + CSS.escape(id) + '"][aria-expanded=true]')?.closest('.ant-select')
    const popup = document.getElementById(id)?.closest('.ant-select-dropdown')
    if (!field || !popup || popup.matches('[class*="-prepare"], [class*="-start"]') ||
      popup.getAnimations().some(a => a.pending || a.playState === 'running')) return false
    const a = field.getBoundingClientRect(), b = popup.getBoundingClientRect()
    return b.width > 0 && b.height > 0 && b.left < a.right && b.right > a.left &&
      Math.min(Math.abs(a.bottom - b.top), Math.abs(a.top - b.bottom)) < 16 &&
      popup.contains(document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2))
  }, list)
  return menu
}

export async function choose(page, name, value, search = value) {
  const select = box(page, name)
  // Finish scrolling the editor before the popup is positioned.
  await select.scrollIntoViewIfNeeded()
  // In an open multi-select Enter toggles the highlighted option before the search.
  if (await select.getAttribute('aria-expanded') !== 'true') await select.press('Enter')
  if (await select.evaluate(el => el.tagName === 'INPUT' && !el.readOnly)) await select.fill(search)
  const menu = await settledMenu(page, select, name)

  // Only painted options, never the virtual accessibility copy. Playwright's
  // automatic alignment can scroll both the popup and the page, removing the
  // row between hit testing and clicking even when it was already in view.
  const rows = menu.locator('.ant-select-item-option:visible:not(.ant-select-item-option-disabled)')
  await rows.first().waitFor()
  const item = rows.getByText(value, { exact: true }).last()
  const inView = await item.evaluateAll(([el]) => {
    if (!el) return false
    const b = el.getBoundingClientRect()
    return el.contains(document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2))
  })
  if (!inView) {
    // A scrolled virtual list may not even have mounted the requested row.
    // Follow the actual highlight for at most one pass before committing.
    const active = menu.locator('.ant-select-item-option-active:visible').getByText(value, { exact: true })
    const seen = new Set()
    while (true) {
      if (await active.isVisible()) return select.press('Enter')
      const current = await select.getAttribute('aria-activedescendant')
      if (seen.has(current)) break
      seen.add(current)
      await select.press('ArrowDown')
    }
  }
  await item.click({ scroll: 'none' })
}

export async function noOverflow(page) {
  const measure = () => page.evaluate(() => {
    const problems = []
    if (document.documentElement.scrollWidth > innerWidth) problems.push('page')
    for (const el of document.querySelectorAll('section, [role=dialog], main, header')) {
      if (el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1) problems.push(el.tagName)
    }
    return problems
  })
  // Chromium can acknowledge a viewport change before ResizeObserver, menus
  // and the React layout commit settle. Only resample a failed measurement.
  // A persistent overflow still reports the exact elements that overflowed.
  const deadline = Date.now() + 2500
  let issues = await measure()
  while (issues.length && Date.now() < deadline) {
    await new Promise(resolve => setTimeout(resolve, 50))
    issues = await measure()
  }
  assert.deepEqual(issues, [])
}

export async function saveProject(page, click, action) {
  const [response] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/v1/projects/apply'),
    click(),
  ])
  assert.equal(response.status(), 200, action)
  const inFlight = response.request().postDataJSON()
  assert.equal(inFlight.change.action, action)
  assert.equal(Object.hasOwn(inFlight, 'proof') || !!inFlight.token, false)
  if (action === 'create') assert.match(inFlight.requestId, /^[0-9a-f-]{36}$/)
  else assert.equal(Object.hasOwn(inFlight, 'requestId'), false)
  return response.json()
}

export async function newProjectFrom(page, url, from, label, name) {
  if (from === 'delivery') {
    await page.goto(url + '/console/projects')
    await button(page, '新建项目').click()
  } else {
    await page.goto(url + '/console/' + from)
    await page.getByRole('link', { name: '前往创建项目' }).click()
  }
  const form = await settledDialog(page)
  await field(form, '项目名称').fill(name)
  await saveProject(page, () => button(form, '保存').click(), 'create')
  if (from === 'delivery') {
    await page.getByRole('heading', { level: 1, name, exact: true }).waitFor()
    await page.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name: '仓库', exact: true }).click()
    await page.getByRole('heading', { name: '代码来源', exact: true }).waitFor()
    const { project } = await api(page, url, 'projects/detail', { id: new URL(page.url()).searchParams.get('project') })
    assert.equal(project.name, name)
    return project
  }
  await text(page, '已选择「' + name + '」').waitFor()
  await noOverflow(page)
  await page.getByRole('link', { name: '返回' + label + '并选中' }).click()
  await page.waitForURL(u => u.pathname === '/console/' + from && u.searchParams.has('project'))
  const { project } = await api(page, url, 'projects/detail', { id: new URL(page.url()).searchParams.get('project') })
  assert.equal(project.name, name)
  return project
}

export async function api(page, url, path, data, status = 200) {
  const route = url + '/api/v1/' + path
  const response = data === undefined ? await page.request.get(route) : await page.request.post(route, { data })
  assert.equal(response.status(), status, 'unexpected HTTP status on ' + path)
  return response.json()
}
export async function bootstrap(page, url, code) {
  const login = { space: 'east', handle: 'owner', password: secret() }
  await api(page, url, 'setup', { ...login, code, displayName: '东区管理员', name: '东区', business: [] })
  await api(page, url, 'login', login)
  return login
}
export async function member(admin, page, url, handle = 'reader', displayName = '协作成员', space = 'east') {
  const initialPassword = secret()
  const row = await api(admin, url, 'iam/members', { handle, displayName, kind: 'person', initialPassword })
  await api(page, url, 'login', { space, handle, password: initialPassword })
  const password = secret()
  await api(page, url, 'me/password', { current: initialPassword, next: password })
  await api(page, url, 'login', { space, handle, password })
  return { ...row, password }
}
export async function enable(admin, url, ...modules) {
  for (const id of modules) {
    const { token } = await api(admin, url, 'modules/' + id + '/preview', { enable: true })
    assert.ok(token, 'blocked module ' + id)
    await api(admin, url, 'modules/apply', { token })
  }
}

export const whole = { project: '*', environment: '*', node: '*', object: '*' }

export async function assign(admin, url, memberId, name, permissions, scope = whole) {
  const role = await api(admin, url, 'iam/roles', { name, permissions })
  return api(admin, url, 'iam/bindings', { memberId, roleId: role.id, roleRevision: role.revision, scopes: [scope] })
}

// Ant can prepare a zoom before the animation exists, or replace it after a
// frame. A one-time getAnimations() snapshot can therefore resolve too early.
// Wait for the open panel itself, including keyboard focus, before resizing.
// Sample computed opacity on frames during opening, not just after motion ends.
export async function opaqueDialog(page, open) {
  await page.evaluate(() => {
    window.dialogFrames = []
    const deadline = performance.now() + 12000
    const sample = () => {
      const el = document.querySelector('.ant-modal[role=dialog]')
      const surface = el?.querySelector('.ant-modal-container')
      if (surface) {
        let opacity = 1
        for (let p = el; p; p = p.parentElement) opacity *= Number(getComputedStyle(p).opacity)
        window.dialogFrames.push([opacity, getComputedStyle(surface).backgroundColor])
      }
      if (performance.now() < deadline && window.dialogFrames.length < 12) requestAnimationFrame(sample)
    }
    requestAnimationFrame(sample)
  })
  await open()
  const dialog = await settledDialog(page)
  await page.waitForFunction(() => window.dialogFrames.length >= 12)
  const frames = await page.evaluate(() => window.dialogFrames)
  assert.ok(frames.every(([opacity, color]) => opacity === 1 && color === 'rgb(255, 255, 255)'), JSON.stringify(frames))
  return dialog
}

export async function settledDialog(page, options) {
  const dialog = page.getByRole('dialog', options)
  await dialog.waitFor()
  if (options) await dialog.and(page.locator(':focus-within')).waitFor()
  await page.waitForFunction(() => {
    const el = document.querySelector('[role=dialog]:focus-within')
    if (!el || el.matches('.ant-zoom-appear, .ant-zoom-enter')) return false
    return getComputedStyle(el).transform === 'none' && !el.getAnimations({ subtree: true }).some(a =>
      a.effect?.getTiming().iterations !== Infinity && (a.pending || a.playState === 'running'))
  })
  return dialog
}

export async function verify(page, password) {
  const dialog = await settledDialog(page)
  await field(dialog, '当前登录密码').fill(password)
  const [response] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith('/review')),
    button(dialog, '验证身份').click(),
  ])
  assert.equal(response.status(), 200, 'sensitive operation review')
  await button(dialog, '确认执行').waitFor()
  return dialog
}

export async function apply(page, password) {
  const dialog = await verify(page, password)
  await button(dialog, '确认执行').click()
  await dialog.waitFor({ state: 'hidden' })
}

// An impact confirmation must not quietly turn back into reauthentication.
export async function acknowledge(page, path = '/review', options) {
  const dialog = await settledDialog(page,options)
  assert.equal(await dialog.locator('input[autocomplete="current-password"], input[autocomplete="one-time-code"]').count(), 0)
  assert.equal(await button(dialog, '验证身份').count(), 0)
  const [response] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith(path)),
    button(dialog, '确认执行').click(),
  ])
  assert.equal(response.status(), 200, 'impact review')
  assert.equal('proof' in response.request().postDataJSON(), false, 'unexpected identity proof')
  await dialog.waitFor({ state: 'hidden' })
}
