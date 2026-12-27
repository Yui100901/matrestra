import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { acknowledge, api, assign, button, enable, field, identifier, member, noOverflow, text } from './live.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'

const applyPath = '**/api/v1/products/apply'

// Hold the first save until both clicks have fired, even on a fast loopback.
async function doubleSave(page) {
  const held = Promise.withResolvers()
  await page.route(applyPath, async route => { await held.promise; await route.continue() }, { times: 1 })
  try {
    const save = button(page, '保存')
    await save.dblclick()
    assert.ok(await save.isDisabled())
  } finally { held.resolve() }
}

// Observe only the product workflow. Account setup and MFA enrollment use
// the real endpoints before this interval. Never log request bodies.
async function routine(page, url, prefix, mfa) {
  const writes = []
  const unexpected = []
  function observe(request) {
    const path = new URL(request.url()).pathname
    if (!path.startsWith('/api/v1/')) return
    if (/\/(login|authenticator|confirmations|password|review|preview)(\/|$)/.test(path) ||
      /"(password|current|code|proof)"\s*:/i.test(request.postData() ?? '')) unexpected.push(path)
    if (path === '/api/v1/products/apply') {
      const { change, token } = request.postDataJSON()
      if (token) unexpected.push('confirmation token')
      writes.push(change.action)
    }
  }
  page.on('request', observe)
  await page.goto(url + '/console/products')
  const create = button(page, '新建产品')
  const save = button(page, '保存')
  const name = field(page, '产品名称')
  const list = () => api(page, url, 'products')
  const start = (await list()).length
  await field(page, '搜索产品').fill('无匹配结果')
  async function submit(action, status = 200, click = () => save.click()) {
    assert.equal(await button(page, '预览变更').count(), 0)
    const before = writes.length
    const [response] = await Promise.all([page.waitForResponse(applyPath), click()])
    assert.equal(response.status(), status, action)
    assert.deepEqual(writes.slice(before), [action])
    assert.deepEqual(unexpected, [])
    const editor = page.getByRole('dialog')
    if (status === 200) await editor.waitFor({ state: 'hidden' })
    else assert.equal(await editor.count(), 1)
    assert.equal(await page.locator('input[type=password], input[autocomplete=one-time-code]').count(), 0)
    return response.json()
  }

  let product
  for (let n = 1; n <= 3; n++) {
    await create.click()
    await page.getByRole('dialog', { name: '新建产品' }).waitFor()
    await name.fill('   ')
    await name.press('Tab')
    await text(page, '请填写产品名称').waitFor()
    assert.ok(await save.isDisabled())
    const value = prefix + ' ' + n
    await name.fill(' ' + value + ' ')
    product = await submit('create')
    assert.equal(product.name, value)
    assert.equal(product.revision, 1)
    await page.waitForURL(url + '/console/products?product=' + product.id)
    await identifier(page, product.id).waitFor()
    await text(page, value).waitFor()
    const rows = await list()
    assert.equal(rows.length, start + n)
    assert.deepEqual(rows.filter(p => p.name === value), [product])
    await noOverflow(page)
  }
  assert.deepEqual(writes, ['create', 'create', 'create'])

  await create.click()
  await name.fill(product.name)
  await submit('create', 409)
  await text(page, '产品名称已被占用，请换一个名称。').waitFor()
  assert.equal(await name.inputValue(), product.name)
  assert.equal((await list()).length, start + 3)
  await button(page, '取消').click()
  await button(page, '放弃编辑').click()
  await page.getByRole('dialog', { name: '新建产品' }).waitFor({ state: 'hidden' })
  await identifier(page, product.id).waitFor()

  await button(page, '修改名称').click()
  assert.ok(await save.isDisabled())
  await name.fill(prefix + ' 改名')
  const renamed = await submit('rename')
  assert.equal(renamed.id, product.id)
  assert.equal(renamed.revision, 2)
  await text(page, renamed.name).waitFor()
  await button(page, '新建版本').click()
  await text(page, '保存后为草稿，发布后才可安装。').waitFor()
  await field(page, '版本名称').fill('1.0')
  const draft = await submit('draft', 200, () => doubleSave(page))
  assert.equal(draft.revision, 3)
  await text(page, '草稿').waitFor()
  assert.deepEqual(writes, ['create', 'create', 'create', 'create', 'rename', 'draft'])
  assert.deepEqual(unexpected, [])
  page.off('request', observe)

  const detail = () => api(page, url, 'products/detail', { id: product.id })
  const { releases } = await detail()
  assert.equal(releases.length, 1)
  assert.equal(releases[0].state, 'draft')
  await api(page, url, 'products/apply', { change: {
    action: 'publish', id: draft.id, revision: draft.revision, releaseId: releases[0].id,
  } }, 403)
  await button(page, '立即发布').click()
  const dialog = page.getByRole('dialog')
  await button(dialog, '确认执行').waitFor()
  assert.equal(await dialog.locator('input[type=password], input[autocomplete=one-time-code]').count(), 0)
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.deepEqual((await detail()).releases, releases)
  await button(page, '立即发布').click()
  await acknowledge(page, '/products/review')
  assert.equal((await detail()).releases[0].state, 'published')
  await button(page, '设置功能权益').click()
  await button(page, '添加功能').click()
  await field(page, '功能名称').fill('使用绘图')
  await field(page, '功能标识').fill('edit')
  await field(page, '权益标识').fill('pro')
  await button(page, '预览变更').click()
  await field(dialog, '当前登录密码').waitFor()
  if (mfa) await field(dialog, '动态码').waitFor()
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  await button(page, '取消').click()
  assert.deepEqual((await detail()).product.features, [])
  await button(page, '全部产品').click()
  assert.equal(await field(page, '搜索产品').inputValue(), '')
  await text(page, renamed.name).waitFor()
}

export async function productSaves(browser) {
  await withHost('dist-license', async (url, _, runtime) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 830 } })
    const errors = []
    for (const page of [admin, editor]) page.on('pageerror', e => errors.push(e.name))
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await api(admin, url, 'me/password/skip', {})
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'products')
    const author = await member(admin, editor, url, 'cataloger', '产品编辑', 'default')
    const grant = await assign(admin, url, author.id, '产品编辑', [
      'products.create', 'products.read', 'products.publish', 'products.policy',
    ])
    for (const [page, login, label] of [[editor, author.password, '成员'], [admin, password, '管理员']]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === admin)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await routine(page, url, label, false)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      await routine(page, url, label + '已绑定', true)
    }
    assert.equal((await api(admin, url, 'products')).length, 12)
    const change = { action: 'create', name: '拒绝新增' }
    await api(editor, url, 'products/apply', { change: { action: 'create', name: '  ' } }, 400)
    await api(editor, url, 'products/apply', { change, requiresProof: false }, 400)
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await api(editor, url, 'products/apply', { change }, 403)
    // Creation alone grants neither the list nor the newly registered detail.
    await assign(admin, url, author.id, '仅建档', ['products.create'])
    await editor.goto(url + '/console/products')
    await button(editor, '新建产品').click()
    await field(editor, '产品名称').fill('仅建档')
    const writes = []
    editor.on('request', r => { if (r.url().endsWith('/products/apply')) writes.push(r.method()) })
    const [response] = await Promise.all([editor.waitForResponse(applyPath), doubleSave(editor)])
    assert.equal(response.status(), 200)
    const created = await response.json()
    await identifier(editor, created.id).waitFor()
    assert.deepEqual(writes, ['POST'])
    assert.equal(await button(editor, '新建版本').count(), 0)
    await api(editor, url, 'products/detail', { id: created.id }, 403)
    await api(editor, url, 'products', undefined, 403)
    await api(editor, url, 'logout', {})
    await api(editor, url, 'products/apply', { change }, 401)
    const all = await api(admin, url, 'products')
    assert.equal(all.length, 13)
    assert.deepEqual(all.filter(p => p.name === created.name), [created])
    const other = await api(admin, url, 'spaces', { name: '另一空间', slug: 'west' })
    await api(admin, url, 'me/switch', { id: other.id })
    const { id, name, revision } = all[0]
    await api(admin, url, 'products/apply', { change: { action: 'rename', id, revision, name: '跨空间' } }, 403)
    await api(admin, url, 'products/apply', { change: { action: 'create', name } })
    assert.equal((await api(admin, url, 'products')).length, 1)
    await editor.close()
    await admin.close()
    assert.deepEqual(errors, [])
    console.log('Product saves: 3 creates each for member and installation root with and without MFA, rename, draft and scoped denials passed')
  }, undefined, 'license')
}
