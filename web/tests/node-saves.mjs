import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { acknowledge, api, assign, button, check, choose, enable, field, identifier, member, noOverflow, settledDialog, text } from './live.mjs'
import { withHost } from './runtime.mjs'
import { header } from '../src/features/inventory/table.ts'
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
    if (/\/(nodes\/(groups\/)?save|nodes\/import\/apply|catalog\/apply)$/.test(path)) {
      const input = request.postDataJSON()
      if (input.token) unexpected.push('unexpected ticket')
      if (input.requestId) keys.add(input.requestId)
      paths.push(path)
    }
  }
  page.on('request', observe)
  async function save(label, endpoint = 'nodes/save') {
    const path = '/api/v1/' + endpoint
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
    const group = await save('保存空组', 'nodes/groups/save')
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
  const changed = await save('保存组名', 'nodes/groups/save')
  assert.equal(changed.revision, 2)
  assert.deepEqual(changed.members, [])
  await text(page, '已保存分组 ' + changed.name + ' · 修订 2').waitFor()
  await noOverflow(page)

  // Import exactly one new row, then use the catalog detail link to add
  // metadata. Both operations must finish without an identity request.
  await page.goto(url + '/console/nodes?import=1')
  const importedName = prefix + '导入'
  const row = [first.id, '', '', importedName, type.id, 1]
  await field(page, '来源说明').fill(prefix + '盘点')
  await field(page, '粘贴表格').fill([header, row].map(r => r.join('\t')).join('\n'))
  await button(page, '预览导入').click()
  await check(page, '选择第2行').check()
  const report = await save('提交新增（1）', 'nodes/import/apply')
  await text(page, '导入完成 · 已写入 1 行').waitFor()
  assert.equal(report.rows.length, 1)
  const imported = report.rows[0]
  assert.equal(imported.name, importedName)
  await page.goto(url + '/console/catalog?resource=' + imported.id)
  await button(page, '设置属性').click()
  const dialog = await settledDialog(page)
  await field(dialog, '字段值').fill('东区')
  const changes = await save('保存属性', 'catalog/apply')
  assert.equal(changes.length, 1)
  assert.equal(changes[0].id, imported.id)
  assert.equal(changes[0].requiresConfirmation, false)
  await text(page, '维护区域 · 东区').waitFor()
  await noOverflow(page)
  page.off('request', observe)
  assert.deepEqual(unexpected, [])
  assert.equal(keys.size, 4, 'a new request id for each creation')
  assert.equal(paths.length, 8)
  return first
}

// The group revision stays the same when a member changes. A deletion
// preview must still notice the new member revision before submitting.
async function retireGroup(page, url, node) {
  const spec = { name: node.name + '临时组', members: [{ id: node.id, revision: node.revision, sceneRole: '主灯' }] }
  const { token } = await api(page, url, 'nodes/groups/review', { group: spec })
  const group = await api(page, url, 'nodes/groups/save', { group: spec, token })
  const current = async () => (await api(page, url, 'nodes/groups')).find(g => g.id === group.id)
  const writes = []
  const observe = request => {
    const path = new URL(request.url()).pathname
    if (path.endsWith('/me/authenticator') || /"(password|code|proof)"\s*:/.test(request.postData() ?? '')) writes.push('identity')
    if (/\/nodes\/groups\/(review|save)$/.test(path)) writes.push(path.split('/').at(-1))
  }
  page.on('request', observe)
  async function open() {
    await page.goto(url + '/console/node-groups')
    await button(text(page, group.name).locator('../..'), '成员与快照').click()
    await button(page, '删除分组').click()
    const dialog = await settledDialog(page, { name: '确认删除分组' })
    await identifier(dialog, group.id).waitFor()
    await text(dialog, '将移出的成员').waitFor()
    await identifier(dialog, node.id).waitFor()
    assert.equal(await dialog.locator('input[type="password"]').count(), 0)
    return dialog
  }
  const cancelled = await open()
  await button(cancelled, '取消').click()
  await cancelled.waitFor({ state: 'hidden' })
  assert.deepEqual(await current(), group)
  assert.deepEqual(writes, [])

  const stale = await open()
  const updated = await api(page, url, 'nodes/save', { change: { action: 'update', name: node.name + '新',
    id: node.id, typeId: node.typeId, version: node.version, revision: node.revision } })
  const [cancel] = await Promise.all([
    page.waitForResponse('**/api/v1/me/confirmations/cancel'),
    button(stale, '确认执行').click(),
  ])
  assert.equal(cancel.status(), 200)
  await text(stale, '影响已变化，请取消并重新预览。').waitFor()
  assert.deepEqual(writes, ['review'])
  assert.equal((await current()).members[0].revision, updated.revision)
  await button(stale, '取消').click()
  await stale.waitFor({ state: 'hidden' })

  const latest = await open()
  await text(latest, updated.name).first().waitFor()
  await noOverflow(page)
  await acknowledge(page, '/nodes/groups/review')
  await text(page, '已删除分组 ' + group.name + ' · 修订 2').waitFor()
  page.off('request', observe)
  assert.deepEqual(writes, ['review', 'review', 'save'])
  assert.equal(await current(), undefined)
  assert.equal((await api(page, url, 'nodes/detail', { id: node.id })).name, updated.name)
}

export async function nodeSaves(browser) {
  await withHost('dist-inventory', async (url, _, runtime) => {
    const root = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 860 } })
    // Direct HTTP on a LAN has getRandomValues but no randomUUID.
    await editor.addInitScript(() => { Object.defineProperty(crypto, 'randomUUID', { value: undefined }) })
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
    const { schema } = await api(root, url, 'catalog/search', {})
    await api(root, url, 'catalog/fields', { revision: schema.revision, field: { name: '维护区域', type: 'text' } })
    const actor = await member(root, editor, url, 'keeper', '节点维护', 'default')
    const grant = await assign(root, url, actor.id, '节点维护', [
      'nodes.types', 'nodes.create', 'nodes.read', 'nodes.manage', 'nodes.groups', 'nodes.import', 'catalog.read', 'catalog.edit',
    ])
    for (const [page, login, prefix] of [[editor, actor.password, '成员'], [root, password, '管理员']]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === root)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await direct(page, url, prefix, type)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      const first = await direct(page, url, prefix + '已绑定', type)
      await retireGroup(page, url, first)
    }
    console.log('Cancelled and stale group deletion, one confirmed removal and preserved nodes with MFA passed')
    const change = { action: 'create', typeId: type.id, version: 1, name: '拒绝新增', endpoints: [] }
    await api(editor, url, 'nodes/save', { change, requiresConfirmation: false }, 400)
    await api(root, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await api(editor, url, 'nodes/save', { change }, 403)
    await api(editor, url, 'nodes/groups/save', { group: { name: '拒绝建组', members: [] } }, 403)
    await api(editor, url, 'logout', {})
    await api(editor, url, 'nodes/save', { change }, 401)
    assert.equal((await api(root, url, 'nodes')).length, 12)
    assert.equal((await api(root, url, 'nodes/groups')).length, 8)
    await Promise.all([editor.close(), root.close()])
    assert.deepEqual(errors, [])
    console.log('Node and empty group saves, new imports and catalog details for member and installation root, with and without MFA, passed')
  }, undefined, 'inventory')
}
