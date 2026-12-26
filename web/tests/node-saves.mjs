import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { api, assign, button, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'

// Observe the workflow only. Setup and factor enrollment use the real
// account APIs outside this interval. Retain no credential or request body.
async function direct(page, url, prefix, type) {
  const unexpected = [], paths = [], keys = new Set()
  const observe = request => {
    const path = new URL(request.url()).pathname
    if (!path.startsWith('/api/v1/')) return
    if (/\/(review|authenticator|confirmations|password|login)(\/|$)/.test(path) ||
      /"(password|current|code|proof)"\s*:/i.test(request.postData() ?? '')) unexpected.push(path)
    if (/\/nodes\/(groups\/)?save$/.test(path)) {
      const input = request.postDataJSON()
      if (input.token) unexpected.push('unexpected ticket')
      if (input.requestId) keys.add(input.requestId)
      paths.push(path)
    }
  }
  page.on('request', observe)
  async function save(label, group = false) {
    const path = group ? '/api/v1/nodes/groups/save' : '/api/v1/nodes/save'
    const count = paths.length
    const [res] = await Promise.all([page.waitForResponse('**' + path), button(page, label).click()])
    assert.equal(res.status(), 200)
    assert.deepEqual(paths.slice(count), [path])
    assert.deepEqual(unexpected, [])
    assert.equal(await page.locator('input[type="password"], input[autocomplete="one-time-code"]').count(), 0)
    return res.json()
  }

  await page.goto(url + '/console/nodes?register=1')
  await choose(page, '选择节点类型', type.name + ' · 版本 1')
  await field(page, '节点名称').fill(prefix + '一号')
  const first = await save('登记并继续')
  await page.getByText(/已保留类型和版本/).waitFor()
  assert.equal(await field(page, '节点名称').inputValue(), '')
  assert.equal(await page.getByRole('dialog').count(), 0)
  await field(page, '节点名称').fill(prefix + '二号')
  const second = await save('保存节点')
  assert.notEqual(first.id, second.id)
  await page.getByRole('link', { name: '查看新节点' }).click()
  await button(page, '编辑节点').click()
  assert.ok(await button(page, '保存节点').isDisabled())
  await field(page, '节点名称').fill(prefix + '新名称')
  const renamed = await save('保存节点')
  assert.equal(renamed.id, second.id)
  assert.equal(renamed.revision, 2)
  await text(page, '已保存 ' + renamed.name + ' · 修订 2').waitFor()
  await page.goto(url + '/console/node-groups')
  for (const n of [1, 2]) {
    await button(page, '新建分组').click()
    const dialog = await settledDialog(page, { name: '新建分组' })
    assert.ok(await button(dialog, '保存空组').isDisabled())
    const name = prefix + '空组' + n
    await field(dialog, '组名').fill(name)
    const group = await save('保存空组', true)
    assert.deepEqual(group.members, [])
    await text(page, '已保存分组 ' + name + ' · 修订 1').waitFor()
    await text(page, name).waitFor()
    await dialog.waitFor({ state: 'hidden' })
  }
  const selected = text(page, prefix + '空组2').locator('../..')
  await button(selected, '成员与快照').click()
  assert.ok(await button(page, '冻结目标').isDisabled())
  await button(page, '编辑分组').click()
  await field(page, '组名').fill(prefix + '分组改名')
  const changed = await save('保存组名', true)
  assert.equal(changed.revision, 2)
  assert.deepEqual(changed.members, [])
  await text(page, '已保存分组 ' + changed.name + ' · 修订 2').waitFor()
  await noOverflow(page)
  page.off('request', observe)
  assert.deepEqual(unexpected, [])
  assert.equal(keys.size, 4, 'a new request id for each creation')
  assert.equal(paths.length, 6)
}

export async function nodeSaves(browser) {
  await withHost('dist-inventory', async (url, _, runtime) => {
    const root = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 860 } })
    const errors = []
    for (const page of [root, editor]) {
      page.on('pageerror', err => errors.push(err.name))
      page.setDefaultTimeout(15000)
    }
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(root, url, 'login', { space: 'default', handle: 'root', password })
    await api(root, url, 'me/password/skip', {})
    await enable(root, url, 'catalog', 'nodes')
    const type = await api(root, url, 'nodes/types/publish', { definition: { name: '照明', kind: 'device',
      schema: { properties: [], events: [], actions: [] } } })
    const actor = await member(root, editor, url, 'keeper', '节点维护', 'default')
    const grant = await assign(root, url, actor.id, '节点维护', [
      'nodes.types', 'nodes.create', 'nodes.read', 'nodes.manage', 'nodes.groups',
    ])
    for (const [page, login, prefix] of [[editor, actor.password, '成员'], [root, password, '管理员']]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === root)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await direct(page, url, prefix, type)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      await direct(page, url, prefix + '已绑定', type)
    }
    const change = { action: 'create', typeId: type.id, version: 1, name: '拒绝新增', endpoints: [] }
    await api(editor, url, 'nodes/save', { change, requiresConfirmation: false }, 400)
    await api(root, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await api(editor, url, 'nodes/save', { change }, 403)
    await api(editor, url, 'nodes/groups/save', { group: { name: '拒绝建组', members: [] } }, 403)
    await api(editor, url, 'logout', {})
    await api(editor, url, 'nodes/save', { change }, 401)
    assert.equal((await api(root, url, 'nodes')).length, 8)
    assert.equal((await api(root, url, 'nodes/groups')).length, 8)
    await Promise.all([editor.close(), root.close()])
    assert.deepEqual(errors, [])
    console.log('Node and empty group creation and rename for member and installation root, with and without MFA, passed')
  }, undefined, 'inventory')
}
