import assert from 'node:assert/strict'
import { observeDirectory, pauseResponse, recheck, resumeResponse } from './authorization-checks.mjs'
import { withHost } from './runtime.mjs'
import { api, assign, bootstrap, box, button, check, choose, enable, field, member, noOverflow,
  settledDialog, settledMenu, text, whole } from './live.mjs'

const coordinates = node => ({ project: 'inventory', environment: 'device', node: node.id, object: node.id })
const desktop = { width: 1440, height: 900 }
const mobile = { width: 320, height: 850 }
const route = '/console/grant-groups'

const directoryPath = '**/api/v1/iam/authorization'

// A reconnect can start another read before the first one finishes.
// Keep every response behind the same barrier, without replacing any data.
async function holdReads(page, path, check) {
  const gate = Promise.withResolvers()
  const pending = []
  const hold = route => {
    const response = gate.promise.then(() => route.continue())
    pending.push(response)
    return response
  }
  await page.route(path, hold)
  try {
    await check(gate.resolve)
  } finally {
    gate.resolve()
    await Promise.all(pending)
    await page.unroute(path, hold)
  }
}

async function checkEditDuringRead(page, writes, remove) {
  const edit = button(page, '编辑授权组'), cancel = button(page, '取消编辑')
  const preview = button(page, '预览组授权')
  const focused = () => edit.evaluate(el => document.activeElement === el)
  const before = writes.length
  await edit.hover()
  const { x, y, width, height } = await edit.boundingBox()
  await page.mouse.down()
  await holdReads(page, directoryPath, async () => {
    const request = page.waitForRequest(directoryPath)
    await recheck(page)
    await request
    const enabled = await edit.isEnabled()
    const hit = await edit.evaluate((el, point) => el.contains(document.elementFromPoint(...point)),
      [x + width / 2, y + height / 2])
    await page.mouse.up()
    assert.ok(hit, 'hiding a name must not move the button out from under the pointer')
    assert.ok(enabled, 'directory reads must not disable local editing')
    await cancel.waitFor()
    await page.getByText(/正在核对权限目录/).waitFor()
    assert.ok(await preview.isDisabled())
    assert.equal(await box(page, '组成员').count(), 0)
    await cancel.click()
    assert.ok(await focused())
    await edit.press('Enter')
    await cancel.waitFor()
    assert.ok(await preview.isDisabled())
  })
  await box(page, '组成员').waitFor()
  // Keep a local change through a failed read without showing stale
  // directory data or allowing the unverified draft to go to preview.
  await choose(page, '组成员', remove)
  await page.keyboard.press('Escape')
  assert.ok(await preview.isEnabled())
  const fail = route => route.fulfill({ status: 503, json: { code: 'unavailable' } })
  await page.route(directoryPath, fail)
  try {
    await button(page, '刷新角色和范围').click()
    await page.getByText(/权限目录读取失败，请重试或取消编辑/).waitFor()
    assert.ok(await preview.isDisabled())
    assert.equal(await box(page, '组成员').count(), 0)
  } finally {
    await page.unroute(directoryPath, fail)
  }
  await button(page, '重试').click()
  await box(page, '组成员').waitFor()
  assert.ok(await preview.isEnabled(), 'the local member change survived the failed read')
  await noOverflow(page)
  await cancel.click()
  assert.ok(await focused())
  assert.equal(writes.length, before)
  console.log('Pointer and keyboard edits survived a directory refresh, with preview blocked and cancel focus restored')
}

export async function checkGroupDevice(browser) {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: desktop })
    const first = await browser.newPage(), second = await browser.newPage()
    const writes = [], errors = []
    page.on('pageerror', error => errors.push(error.name))
    page.on('request', request => {
      if (request.method() !== 'POST') return
      const path = request.url().slice((url + '/api/v1/').length)
      if (path.startsWith('iam/')) writes.push({ path, data: request.postDataJSON() })
    })
    page.setDefaultTimeout(15000)
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'actions', 'projects')
    const inventory = await browser.newPage()
    const registrar = await member(admin, inventory, url, 'registrar', '资产登记')
    await assign(admin, url, registrar.id, '登记设备和项目', ['nodes.types', 'nodes.define', 'nodes.create',
      'nodes.read', 'nodes.manage', 'projects.create', 'projects.read'])
    const maker = await member(admin, page, url, 'maker', '授权人员')
    const one = await member(admin, first, url, 'first', '值班员')
    const two = await member(admin, second, url, 'second', '值班员')
    const ids = [one.id, two.id].sort()
    const management = await assign(admin, url, maker.id, '授权管理', ['iam.roles', 'iam.bindings', 'iam.members'])
    const type = await api(inventory, url, 'nodes/types/publish', { definition: { name: '照明设备', kind: 'device',
      schema: { actions: [], events: [], properties: [] } } })
    const lamp = name => api(inventory, url, 'nodes/save', { change: {
      action: 'create', name, typeId: type.id, version: type.version, endpoints: [],
    } })
    const main = await lamp('101 室主灯')
    const twin = await lamp(main.name)
    const hidden = await lamp('未开放的灯')
    const sc = coordinates(main)
    await api(inventory, url, 'projects/apply', { change: { action: 'create', name: '候选项目' } })
    const names = await api(admin, url, 'iam/roles', { name: '仅查看两台设备', permissions: ['nodes.read'] })
    const readNames = () => api(admin, url, 'iam/bindings', { memberId: maker.id, roleId: names.id,
      roleRevision: names.revision, scopes: [sc, coordinates(twin)] })
    const access = await readNames()
    const delegate = (permission, scope) => api(admin, url, 'iam/delegation', { memberId: maker.id, permission, scope })
    const ceiling = await delegate('actions.read', whole)
    await delegate('actions.run', coordinates(twin))
    await delegate('projects.read', whole)
    const existing = await api(admin, url, 'iam/roles', { name: '灯具回执', permissions: ['actions.read'] })
    await api(admin, url, 'iam/roles', { name: '另一台的动作', permissions: ['actions.read', 'actions.run'] })
    await api(admin, url, 'iam/roles', { name: '跨模块无交集', permissions: ['projects.read', 'actions.read'] })
    await observeDirectory(page)
    await page.goto(url + route)
    const click = name => button(page, name).click()
    await field(page, '搜索授权组').waitFor()
    assert.equal(await box(page, '资源角色').count(), 0)
    await click('新建授权组')
    const title = '两人值班'
    const people = ['值班员 · first', '值班员 · second']
    await field(page, '组名称').fill(title)
    for (const name of people) await choose(page, '组成员', name)
    await page.keyboard.press('Escape')
    const end = '2099-04-02T09:00'
    await field(page, '结束时间').fill(end)
    await click('先选设备')
    const select = box(page, '搜索设备')
    await select.press('Enter')
    const menu = await settledMenu(page, select, '搜索设备')
    const values = menu.locator('.ant-select-item-option-content')
    // The raw directory may carry a third, unnamed scope for the ID picker.
    // Neither that scope nor its name contributes to the device suggestions.
    const raw = (await api(page, url, 'iam/authorization')).targets.filter(t => t.id === hidden.id)
    assert.ok(raw.length && raw.every(t => !t.name))
    assert.deepEqual((await values.allTextContents()).sort(), [main, twin].map(t => t.name + ' · ' + t.id).sort())
    await select.fill('101室主灯')
    await values.filter({ hasText: twin.id }).click()
    const candidates = page.getByRole('region', { name: '此设备可委派的权限' })
    const point = '查看设备动作与业务回执'
    await text(candidates, '向单台设备发送动作').waitFor()
    await choose(page, '搜索设备', main.name + ' · ' + main.id, '101室主灯')
    await text(candidates, point).waitFor()
    assert.equal(await text(candidates, '向单台设备发送动作').count(), 0)
    const search = field(page, '搜索权限')
    for (const term of ['动作　回执', 'actions.read']) {
      await search.fill(term)
      await text(candidates, point).waitFor()
    }
    assert.ok(await button(page, '预览组授权').isDisabled())
    assert.equal(await page.getByRole('checkbox', { checked: true }).count(), 0)
    assert.ok(!(await page.locator('main').innerText()).includes(hidden.name))
    assert.deepEqual(writes, [])
    const roles = box(page, '资源角色')
    await roles.press('Enter')
    const choices = await settledMenu(page, roles, '资源角色')
    const options = choices.locator('.ant-select-item-option-content')
    assert.deepEqual(await options.allTextContents(), [existing.name])
    await options.first().click()
    assert.deepEqual(writes, [])
    const preview = async role => {
      const [request] = await Promise.all([
        page.waitForRequest('**/iam/changes/preview'), click('预览组授权'),
      ])
      const { createGroup: intent } = request.postDataJSON()
      assert.deepEqual(intent.memberIds.toSorted(), ids)
      assert.deepEqual(intent.scopes, [sc])
      assert.equal(intent.roleId, role.id)
      assert.equal(intent.roleRevision, role.revision)
      assert.equal(intent.endsAt, await field(page, '结束时间').evaluate(input => Date.parse(input.value)))
      const review = await settledDialog(page, { name: '新建授权组 · 核对影响' })
      // During a directory check the dialog is open but labels are masked.
      await review.getByText(main.name, { exact: false }).first().waitFor()
      const summary = await review.innerText()
      for (const name of [...people, main.name]) assert.ok(summary.includes(name))
      await noOverflow(page)
      return review
    }
    const cancel = async review => {
      await button(review, '取消').click()
      await review.waitFor({ state: 'hidden' })
    }
    await cancel(await preview(existing))
    await page.setViewportSize(mobile)
    const toRole = async name => {
      await click('创建资源角色并返回')
      await field(page, '角色名称').fill(name)
      assert.equal(await search.inputValue(), 'actions.read')
      assert.ok(!await check(page, point).isChecked(), 'a recommendation never checks a permission')
      await check(page, point).check()
      await noOverflow(page)
    }
    const intact = async () => {
      assert.equal(await field(page, '组名称').inputValue(), title)
      assert.equal(await field(page, '结束时间').inputValue(), end)
      await text(candidates, point).waitFor()
      const tags = page.locator('label').filter({ has: box(page, '组成员') }).locator('.ant-select-selection-item-content')
      assert.deepEqual((await tags.allTextContents()).sort(), people.toSorted())
      assert.ok(!new URL(page.url()).search.includes('actions.read'))
      assert.ok(!decodeURIComponent(page.url()).includes(main.name))
      await noOverflow(page)
    }
    await toRole('放弃建档')
    await click('取消并返回授权组')
    await intact()
    assert.deepEqual(writes.map(r => r.path), ['iam/changes/preview'])
    await cancel(await preview(existing))
    await toRole('仅查看主灯回执')
    // The role save returns to the draft and refreshes the directory.
    // Its server event starts a second read after /me. Deliberately put
    // that check between pointer down and up, before the actual preview.
    await holdReads(page, '**/api/v1/me', async resume => {
      await Promise.all([page.waitForRequest('**/api/v1/me'), click('保存角色')])
      await text(page, '新建资源角色已完成').waitFor()
      await intact()
      await holdReads(page, directoryPath, async () => {
        const submit = button(page, '预览组授权')
        await submit.hover()
        assert.ok(await submit.isEnabled())
        await page.mouse.down()
        const refresh = page.waitForRequest(directoryPath)
        resume()
        await refresh
        await text(page, '正在核对权限目录，完成后可继续预览。').waitFor()
        await candidates.waitFor({ state: 'hidden' })
        assert.ok(await submit.isDisabled())
        await page.mouse.up()
        assert.equal(await page.getByRole('dialog').count(), 0)
      })
    })
    await intact()
    assert.deepEqual(writes.map(r => r.path), [
      'iam/changes/preview', 'iam/changes/preview', 'iam/changes/preview', 'iam/changes/apply',
    ])
    const directory = () => api(page, url, 'iam/authorization')
    const before = await directory()
    const created = before.roles.find(r => r.name === '仅查看主灯回执')
    assert.deepEqual(created.permissions, ['actions.read'])
    assert.equal(before.groups.length, 0)
    assert.ok(!before.bindings.some(b => b.roleId === created.id))
    await cancel(await preview(created))

    // No cached option, device name or count may survive losing node read.
    const hiddenReview = await preview(created)
    const revoke = binding => api(admin, url, 'iam/bindings/revoke', { id: binding.id, revision: binding.revision })
    await revoke(access)
    await hiddenReview.getByText(/授权记录已更新/).waitFor()
    assert.ok(await button(hiddenReview, '确认提交').isDisabled())
    await cancel(hiddenReview)
    await page.getByText(/暂无可按名称查找的设备/).waitFor()
    assert.equal(await candidates.count(), 0)
    assert.equal(await select.count(), 0)
    assert.ok((await directory()).targets.every(t => !t.name))
    assert.doesNotMatch(await page.locator('main').textContent(), /101 室主灯|未开放的灯|匹配 \d+ 个具体资源/)
    assert.ok(await button(page, '预览组授权').isDisabled())
    await readNames()
    await intact()
    const changed = await api(inventory, url, 'nodes/save', { change: { action: 'update', name: '更名后主灯',
      id: main.id, typeId: type.id, version: type.version, revision: main.revision } })
    await click('刷新角色和范围')
    await page.getByText(/设备已变化或不可用/).waitFor()
    assert.ok(await button(page, '预览组授权').isDisabled())
    await choose(page, '搜索设备', changed.name + ' · ' + changed.id, changed.name)
    assert.ok(await button(page, '预览组授权').isDisabled(), 'a changed device clears the role')
    await choose(page, '资源角色', created.name)
    await api(admin, url, 'iam/delegation/revoke', { id: ceiling.id, revision: ceiling.revision })
    await page.getByText(/请核对角色状态、委派范围和有效期/).waitFor()
    assert.ok(await button(page, '预览组授权').isDisabled())
    assert.equal(writes.filter(r => r.path === 'iam/groups').length, 0)
    const renewed = await delegate('actions.read', sc)
    await intact()
    // Expiry without any click or server event must close the preview gate.
    await page.clock.install()
    const shortly = await page.evaluate(() => {
      const now = new Date()
      return new Date(+now - now.getTimezoneOffset() * 60000 + 180000).toISOString().slice(0, 16)
    })
    await field(page, '结束时间').fill(shortly)
    assert.ok(await button(page, '预览组授权').isEnabled())
    await page.clock.fastForward(240000)
    await text(page, '结束时间须晚于当前和开始时间').waitFor()
    assert.ok(await button(page, '预览组授权').isDisabled())
    await page.clock.setSystemTime(new Date())
    await field(page, '结束时间').fill(end)
    await intact()
    await page.setViewportSize({ width: 390, height: 844 })
    await click('预览组授权')
    const final = await settledDialog(page, { name: '新建授权组 · 核对影响' })
    assert.ok((await final.innerText()).includes(changed.name))
    await button(final, '确认提交').click()
    await text(page, '新建授权组已完成，已记录审计。').waitFor()
    const group = (await directory()).groups.find(g => g.name === title)
    assert.equal(new URL(page.url()).searchParams.get('group'), group.id)
    assert.equal(group.roleId, created.id)
    assert.deepEqual(group.scopes, [sc])
    assert.deepEqual(group.memberIds.toSorted(), ids)
    assert.equal(writes.filter(r => r.path === 'iam/groups').length, 1)
    await noOverflow(page)

    // The collection owns its filter and focus. Invalid and repeated keys
    // never fall through to a valid object's editor.
    await click('全部授权组')
    const filter = field(page, '搜索授权组')
    await filter.fill('两人')
    await button(page, title).press('Enter')
    await click('编辑授权组')
    await click('取消编辑')
    assert.ok(await button(page, '编辑授权组').evaluate(el => document.activeElement === el))
    await page.goBack()
    await button(page, title).waitFor()
    assert.equal(await filter.inputValue(), '两人')
    assert.ok(await button(page, title).evaluate(el => document.activeElement === el))
    for (const key of ['missing', group.id + '&group=' + group.id]) {
      await page.goto(url + route + '?group=' + key)
      await page.getByText(/授权组不可用，请重新选择/).waitFor()
      assert.equal(await button(page, '编辑授权组').count(), 0)
    }
    // Repeat from a saved URL in a fresh document. The original create
    // and immediate return to the filtered list are checked independently.
    await page.goto(url + route + '?group=' + group.id)
    // The owner's fallback ID wraps onto an additional line at 320 px.
    const original = page.viewportSize()
    for (const size of [{ width: 320, height: 760 }, desktop, original]) {
      await page.setViewportSize(size)
      await checkEditDuringRead(page, writes, people[1])
    }
    // Withdrawal remains possible after losing delegation, without
    // regenerating the remaining member's binding or adding a new scope.
    const kept = (await directory()).bindings.find(b => b.groupId === group.id && b.memberId === one.id)
    await api(admin, url, 'iam/delegation/revoke', { id: renewed.id, revision: renewed.revision })
    await page.goto(url + route + '?group=' + group.id)
    await click('编辑授权组')
    await page.getByText(/本人委派上限不足/).waitFor()
    await choose(page, '组成员', people[1])
    await page.keyboard.press('Escape')
    await click('预览组授权')
    const withdrawal = await settledDialog(page, { name: '编辑授权组 · 核对影响' })
    const removed = withdrawal.locator('dl > div').filter({ hasText: '移除成员' }).locator('dd')
    assert.equal(await removed.innerText(), people[1])
    await button(withdrawal, '确认提交').click()
    await text(page, '编辑授权组已完成，已记录审计。').waitFor()
    const after = await directory()
    assert.deepEqual(after.groups.find(g => g.id === group.id).memberIds, [one.id])
    assert.deepEqual(after.bindings.filter(b => b.groupId === group.id && !b.revoked).map(b => b.id), [kept.id])
    assert.equal(writes.filter(r => r.path === 'iam/groups/update').length, 1)
    // An earlier, successful read cannot restore the editor after live revocation.
    const sent = writes.length
    await page.goto(url + route + '?group=' + group.id)
    await click('编辑授权组')
    await box(page, '组成员').waitFor()
    await pauseResponse(page, '/iam/authorization')
    await recheck(page)
    await page.waitForFunction(() => !!window.finishInspection)
    await page.getByText(/正在核对权限目录/).waitFor()
    await api(admin, url, 'iam/bindings/revoke', { id: management.id, revision: management.revision })
    await text(page, '没有访问权限').waitFor()
    await resumeResponse(page)
    assert.equal(await button(page, '取消编辑').count(), 0)
    assert.equal(await button(page, '预览组授权').count(), 0)
    const body = await page.locator('body').innerText()
    for (const value of [title, ...people]) assert.ok(!body.includes(value))
    await api(page, url, 'iam/authorization', undefined, 403)
    assert.equal(writes.length, sent)
    assert.deepEqual(errors, [])
    await Promise.all([first, second, page, inventory, admin].map(tab => tab.close()))
    console.log('Device-first groups, intersected ceilings, hidden names, drafts, stale targets and explicit group details passed')
  }, run => run('setup-code'), 'complete')
}
