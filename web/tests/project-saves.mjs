import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { acknowledge, api, assign, button, enable, field, member, noOverflow, saveProject, settledDialog, text } from './live.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'

// Observe the whole workflow, including any background verification attempts.
// Keep only action names. A failing assertion must never echo credentials.
async function routine(page, url, name) {
  await page.goto(url + '/console/projects')
  await button(page, '新建项目').waitFor()
  const writes = []
  const unexpected = []
  const observe = request => {
    const path = new URL(request.url()).pathname
    if (!path.startsWith('/api/v1/')) return
    if (/\/(login|authenticator|confirmations|review)(\/|$)/.test(path)) unexpected.push(path)
    if (path.endsWith('/projects/apply')) writes.push(request.postDataJSON().change.action)
    if (/"(proof|password|code)"\s*:/.test(request.postData() ?? '')) unexpected.push(path)
  }
  page.on('request', observe)
  const enter = async (label, action, value, kind) => {
    await button(page, action).click()
    const form = await settledDialog(page)
    await field(form, label).fill(value)
    const result = await saveProject(page, () => button(form, '保存').evaluate(b => { b.click(); b.click() }), kind)
    await form.waitFor({ state: 'hidden' })
    return result
  }
  const created = await enter('项目名称', '新建项目', name, 'create')
  await enter('环境名称', '新增环境', '预发布', 'environment')
  await text(page, '预发布').first().waitFor()
  await noOverflow(page)
  const detail = () => api(page, url, 'projects/detail', { id: created.id })
  const saved = await detail()
  assert.equal(saved.project.revision, 2)
  assert.equal(saved.environments.length, 1)
  assert.deepEqual(saved.references, [])
  await button(page, '预览删除').click()
  const dialog = await settledDialog(page)
  await dialog.getByText(/预发布/).waitFor()
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.deepEqual(await detail(), saved)
  assert.deepEqual(writes, ['create', 'environment'])
  assert.deepEqual(unexpected, [])
  page.off('request', observe)
  await button(page, '预览删除').click()
  await acknowledge(page, '/projects/review')
  await text(page, '已删除项目，共享资源已保留').waitFor()
  assert.equal((await api(page, url, 'projects/search', {})).total, 0)
}

export async function projectSaves(browser) {
  await withHost('dist-projects', async (url, _, runtime) => {
    const admin = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    const editor = await browser.newPage({ viewport: { width: 390, height: 844 } })
    const errors = []
    for (const page of [admin, editor]) page.on('pageerror', e => errors.push(e.name))
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await api(admin, url, 'me/password/skip', {})
    await enable(admin, url, 'catalog', 'projects')
    const author = await member(admin, editor, url, 'planner', '项目维护人', 'default')
    const grant = await assign(admin, url, author.id, '项目维护', ['projects.create', 'projects.read', 'projects.manage'])
    for (const [page, login, label] of [[editor, author.password, '授权成员'], [admin, password, '安装管理员']]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === admin)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await routine(page, url, label)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      await routine(page, url, label + '已绑定')
    }
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    const change = { action: 'create', name: '拒绝新增' }
    await api(editor, url, 'projects/apply', { change }, 403)
    await api(editor, url, 'logout', {})
    await api(editor, url, 'projects/apply', { change }, 401)
    const project = await api(admin, url, 'projects/apply', { change: { action: 'create', name: '隔离' } })
    const other = await api(admin, url, 'spaces', { name: '另一空间', slug: 'west' })
    await api(admin, url, 'me/switch', { id: other.id })
    await api(admin, url, 'projects/apply', { change: { action: 'environment', name: '跨空间',
      projectId: project.id, revision: project.revision } }, 403)
    assert.equal((await api(admin, url, 'projects/search', {})).total, 0)
    assert.deepEqual(errors, [])
    await editor.close()
    await admin.close()
    console.log('Project saves for member and installation root with and without MFA, deletion, revocation and isolation passed')
  }, undefined, 'projects')
}
