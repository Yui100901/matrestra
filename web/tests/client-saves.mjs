import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { acknowledge, api, assign, button, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'

const endpoint = '**/api/v1/clients/apply'
const redirectUri = 'com.example.visitors:/callback'

async function saveRegistration(page, url, label, machine) {
  const calls = []
  const identity = []
  let memberReads = 0
  function observe(request) {
    const path = new URL(request.url()).pathname
    if (!path.startsWith('/api/v1/')) return
    if (path.endsWith('/iam/members')) memberReads++
    if (/\/(login|authenticator|password)(\/|$)/.test(path) || /"(password|current|code|proof)"\s*:/i.test(request.postData() ?? '')) {
      identity.push(path)
    }
    if (/\/clients\/(apply|preview|review)$/.test(path)) {
      const body = request.postDataJSON()
      calls.push([path.split('/').at(-1), body.change?.action ?? body.action, !!body.token])
    }
  }
  await page.goto(url + '/console/clients')
  await button(page, '登记控制端应用').waitFor()
  page.on('request', observe)
  const count = async () => (await api(page, url, 'clients/list', {})).apps.length
  const before = await count()
  await button(page, '登记控制端应用').click()
  const dialog = await settledDialog(page)
  assert.equal(memberReads, 0)
  if (machine) {
    await dialog.getByRole('radio', { name: '服务端机器' }).check()
    await choose(page, '机器成员', machine.displayName + ' · ' + machine.handle)
  } else await field(dialog, '固定回调地址').fill(redirectUri)
  await field(dialog, '应用名称').fill('   ')
  const save = button(dialog, '保存')
  assert.ok(await save.isDisabled())
  await field(dialog, '应用名称').fill(' ' + label + ' ')
  assert.equal(await button(dialog, '预览影响').count(), 0)
  assert.equal(await dialog.locator('input[type=password], input[autocomplete=one-time-code]').count(), 0)
  const held = Promise.withResolvers()
  await page.route(endpoint, async route => { await held.promise; await route.continue() }, { times: 1 })
  const response = page.waitForResponse(endpoint)
  try { await save.dblclick() } finally { held.resolve() }
  const result = await response
  assert.equal(result.status(), 200)
  const { application, grant, secret } = await result.json()
  assert.ok(!grant && !secret && !application.enabled && !application.hasKey)
  assert.equal(application.revision, 1)
  assert.equal(application.registration.name, label)
  await dialog.waitFor({ state: 'hidden' })
  await text(page, '应用 ID ' + application.id + ' · 修订 1').waitFor()
  assert.equal(new URL(page.url()).searchParams.get('app'), application.id)
  assert.equal(await count(), before + 1)
  assert.deepEqual(calls, [['apply', 'register', false]])
  await noOverflow(page)
  assert.equal(memberReads, machine ? 1 : 0)
  const registration = machine ? { name: label, kind: 'machine', machineId: machine.id } : { name: label, kind: 'public', redirectUri }
  await api(page, url, 'clients/apply', { change: { action: 'register', registration } }, 409)
  assert.equal(await count(), before + 1)
  if (machine) {
    assert.equal(application.registration.machineId, machine.id)
    assert.ok(await button(page, '启用应用').isDisabled())
    assert.deepEqual(identity, [])
    page.off('request', observe)
    return application
  }
  const change = { action: 'enable', appId: application.id, revision: 1 }
  await api(page, url, 'clients/apply', { change }, 403)
  await button(page, '启用应用').click()
  await button(dialog, '确认执行').waitFor()
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.deepEqual(calls.slice(1), [['preview', 'enable', false]])
  await button(page, '启用应用').click()
  await button(dialog, '确认执行').waitFor()
  await acknowledge(page, '/clients/review')
  await text(page, '应用 ID ' + application.id + ' · 修订 2').waitFor()
  assert.deepEqual(calls.filter(([op]) => op !== 'preview'), [
    ['apply', 'register', false], ['review', 'enable', false], ['apply', 'enable', true],
  ])
  await api(page, url, 'clients/review', { change }, 409)
  assert.deepEqual(identity, [])
  page.off('request', observe)
  return application
}

// Another authorized operator rotates after the dialog opens. A stale
// preview must fail before the browser transmits the entered password.
async function staleRotation(admin, editor, url, password, editorPassword) {
  const member = await api(admin, url, 'iam/members', { handle: 'service', displayName: '服务', kind: 'application' })
  const registration = { name: '服务应用', kind: 'machine', machineId: member.id }
  const { application } = await api(editor, url, 'clients/apply', { change: { action: 'register', registration } })
  await editor.goto(url + '/console/clients?app=' + application.id)
  await button(editor, '轮换机器密钥').click()
  const dialog = await settledDialog(editor)
  await field(dialog, '当前登录密码').fill(editorPassword)
  const change = { action: 'rotate', appId: application.id, revision: 1 }
  const { token } = await api(admin, url, 'clients/review', { change, proof: { password } })
  await api(admin, url, 'clients/apply', { change, token })
  const proofs = []
  const watch = req => { if (req.url().endsWith('/clients/review')) proofs.push(req.method()) }
  editor.on('request', watch)
  await button(dialog, '验证身份').click()
  await dialog.getByText(/内容已被修改.*请取消并重新核对影响/).waitFor()
  assert.ok(!await field(dialog, '当前登录密码').inputValue())
  await field(dialog, '当前登录密码').fill(editorPassword)
  assert.ok(await button(dialog, '验证身份').isDisabled())
  editor.off('request', watch)
  assert.deepEqual(proofs, [])
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal((await api(admin, url, 'clients/list', { appId: application.id })).apps[0].keyVersion, 1)
}

export async function clientSaves(browser) {
  await withHost('dist-flows', async (url, _, runtime) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 830 } })
    const errors = []
    for (const page of [admin, editor]) page.on('pageerror', e => errors.push(e.name))
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await api(admin, url, 'me/password/skip', {})
    await enable(admin, url, 'catalog', 'projects', 'engine', 'scenes', 'clients')
    const author = await member(admin, editor, url, 'registrar', '登记人员', 'default')
    const grant = await assign(admin, url, author.id, '应用登记和启停', ['clients.read', 'clients.create', 'clients.manage', 'clients.keys'])
    await staleRotation(admin, editor, url, password, author.password)
    let app
    for (const [page, login, label] of [[editor, author.password, '成员'], [admin, password, '安装管理员']]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === admin)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await saveRegistration(page, url, label)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      app = await saveRegistration(page, url, label + '已绑定')
    }
    const machine = await api(admin, url, 'iam/members', { handle: 'daemon', displayName: '机器', kind: 'application' })
    const change = { action: 'register', registration: { name: '机器应用', kind: 'machine', machineId: machine.id } }
    const application = await saveRegistration(admin, url, '机器应用', machine)
    await api(editor, url, 'clients/apply', { change }, 409)
    const rotate = { action: 'rotate', appId: application.id, revision: 1 }
    await api(editor, url, 'clients/apply', { change: rotate }, 403)
    await api(editor, url, 'clients/apply', { change: rotate, requiresProof: false }, 400)
    await api(editor, url, 'clients/review', { change: rotate, proof: { password: author.password } }, 403)
    await editor.goto(url + '/console/clients?app=' + application.id)
    await text(editor, '应用 ID ' + application.id + ' · 修订 1').waitFor()
    await button(editor, '轮换机器密钥').click()
    await field(editor, '当前登录密码').waitFor()
    await field(editor, '动态码').waitFor()
    await button(editor, '取消').click()
    assert.ok(!(await api(editor, url, 'clients/list', { appId: application.id })).apps[0].hasKey)
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await api(editor, url, 'clients/apply', { change }, 403)
    const other = await api(admin, url, 'spaces', { name: '另一空间', slug: 'west' })
    await api(admin, url, 'me/switch', { id: other.id })
    await api(admin, url, 'clients/review', { change: { action: 'disable', appId: app.id, revision: 2 } }, 403)
    await api(admin, url, 'clients/apply', { change }, 403)
    await api(admin, url, 'clients/apply', { change: { action: 'register', registration: app.registration } })
    assert.equal((await api(admin, url, 'clients/list', {})).apps.length, 1)
    await editor.close()
    await admin.close()
    assert.deepEqual(errors, [])
    console.log('Client registration and enable for members and installation root with and without MFA, machine proof, revocation and isolation passed')
  }, undefined, 'flows')
}
