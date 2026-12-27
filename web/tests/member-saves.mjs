import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { api, assign, button, choose, field, member, secret, settledDialog, text } from './live.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'

// Retain field names and counts only. A new person's initial password
// belongs to that person. It must never stand in for the operator's proof.
async function routine(page, url, prefix, root, mfa) {
  await page.goto(url + '/console/members')
  const search = field(page, '搜索成员')
  await search.waitFor()
  const writes = []
  const observe = request => {
    const path = new URL(request.url()).pathname
    if (path === '/api/v1/me/authenticator') writes.push(['factor'])
    if (request.method() !== 'POST') return
    const body = request.postDataJSON() ?? {}
    writes.push([path, Object.keys(body).sort(), !!body.initialPassword])
  }
  const list = () => api(page, url, 'iam/members')
  const start = (await list()).length
  const created = []
  page.on('request', observe)
  for (const kind of ['person', 'automation']) {
    const handle = prefix + '-' + kind
    await search.fill(handle)
    await button(page, '添加成员').click()
    const dialog = await settledDialog(page)
    await field(dialog, '账号').fill(handle)
    await field(dialog, '显示名称').fill('成员 ' + handle)
    if (kind === 'person') await field(dialog, '临时密码').fill(secret())
    else {
      await choose(page, '身份类型', '自动化账号')
      await field(dialog, '临时密码').waitFor({ state: 'detached' })
    }
    assert.equal(await dialog.locator('[autocomplete=current-password], [autocomplete=one-time-code]').count(), 0)
    const [response] = await Promise.all([page.waitForResponse(r =>
      r.url().endsWith('/api/v1/iam/members') && r.request().method() === 'POST'), button(dialog, '添加').click()])
    assert.equal(response.status(), 200)
    created.push((await response.json()).id)
    await dialog.waitFor({ state: 'hidden' })
    const row = page.getByRole('group', { name: handle, exact: true })
    await text(row, kind === 'person' ? '待改密' : '已启用').waitFor()
    assert.equal(new URL(page.url()).pathname, '/console/members')
    assert.equal(await search.inputValue(), handle)
    assert.deepEqual(writes.splice(0), [['/api/v1/iam/members', ['displayName', 'handle', 'initialPassword', 'kind'], kind === 'person']])
  }
  const all = await list()
  assert.equal(all.length, start + 2)
  assert.equal(all.filter(m => created.includes(m.id)).length, 2)
  page.off('request', observe)
  const entry = all.find(m => m.id === created[0])
  assert.equal(!!entry.canResetPassword, root)
  await page.goto(url + '/console/members?member=' + entry.id)
  await text(page, '待改密').waitFor()
  const reset = button(page, '重置密码')
  if (!root) {
    assert.equal(await reset.count(), 0)
    await api(page, url, 'iam/members/password/preview', { id: entry.id, revision: entry.revision }, 403)
    return
  }
  await reset.click()
  const review = await settledDialog(page, { name: '签发一次性临时密码' })
  await field(review, '当前登录密码').waitFor()
  if (mfa) await field(review, '动态码').waitFor()
  else assert.equal(await field(review, '动态码').count(), 0)
  await button(review, '取消').click()
  await review.waitFor({ state: 'hidden' })
  assert.equal((await list()).find(m => m.id === entry.id).revision, entry.revision)
}

export async function memberSaves(browser) {
  await withHost('dist', async (url, _, runtime) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 800 } })
    const errors = []
    for (const page of [admin, editor]) {
      page.setDefaultTimeout(15000)
      page.on('pageerror', err => errors.push(err.name))
    }
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await api(admin, url, 'me/password/skip', {})
    const user = await member(admin, editor, url, 'directory', '成员维护', 'default')
    const binding = await assign(admin, url, user.id, '只维护成员', ['iam.members'])
    for (const [page, current, name] of [[editor, user.password, 'editor'], [admin, password, 'admin']]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === admin)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await routine(page, url, name, page === admin, false)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: current })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      await routine(page, url, name + '-mfa', page === admin, true)
    }
    const denied = { handle: 'unused', displayName: '未授权', kind: 'automation' }
    await api(admin, url, 'iam/bindings/revoke', { id: binding.id, revision: binding.revision })
    await api(editor, url, 'iam/members', denied, 403)
    await api(editor, url, 'logout', {})
    await api(editor, url, 'iam/members', denied, 401)
    assert.equal((await api(admin, url, 'iam/members')).some(m => m.handle === denied.handle), false)
    await editor.close()
    await admin.close()
    assert.deepEqual(errors, [])
    console.log('Eight member saves, directory and installation roles, MFA on and off, cancellation and revoked sessions passed')
  }, undefined, 'lab_full')
}
