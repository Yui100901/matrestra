import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { changedTarget, checkGroupMembers, checkWhileReading, holdDirectoryChecks, observeDirectory, resumeResponse } from './authorization-checks.mjs'
import { api, assign, bootstrap, box, button, check, choose, enable, field, member, noOverflow, settledDialog, text, whole } from './live.mjs'

const narrow = { width: 390, height: 844 }
const route = '/console/grant-groups'

async function noResources(browser) {
  await withHost('dist-inventory', async (url, code) => {
    const page = await browser.newPage({ viewport: narrow })
    await bootstrap(page, url, code)
    await enable(page, url, 'catalog', 'nodes')
    await page.goto(url + route)
    await page.getByText(/还没有只含资源权限的已启用角色/).waitFor()
    await button(page, '新建授权组').click()
    await field(page, '组名称').fill('首组')
    assert.ok(await box(page, '资源角色').isDisabled())
    await button(page, '创建资源角色并返回').click()
    await field(page, '角色名称').fill('节点查看')
    assert.equal(await check(page, '登记节点').count(), 0)
    await check(page, '查看节点详情').check()
    await page.getByText(/没有可选的具体资源/).waitFor()
    assert.ok(await button(page, '保存角色').isDisabled())
    await noOverflow(page)
    await button(page, '取消并返回授权组').click()
    assert.equal(await field(page, '组名称').inputValue(), '首组')
    assert.equal((await api(page, url, 'iam/authorization')).roles.some(r => r.name === '节点查看'), false)
    await page.close()
    console.log('Space-only roles, absent resources and cancellation with an intact group draft passed')
  }, run => run('setup-code'), 'inventory')
}

// A directory check may start between pressing and releasing the button.
// Opening or cancelling a local draft must not send a role or group change.
async function roleDraftDuringCheck(page, people, end) {
  const create = button(page, '创建资源角色并返回')
  const submit = button(page, '预览组授权')
  const ready = page.getByRole('button', { name: '预览组授权', exact: true, disabled: false })
  const save = button(page, '保存角色')
  const search = field(page, '搜索权限')
  const name = field(page, '角色名称')
  const point = check(page, '查看设备动作与业务回执')
  const writes = []
  function record(request) {
    if (request.method() === 'POST' && request.url().includes('/api/v1/iam/')) writes.push(new URL(request.url()).pathname)
  }
  async function duringRead(inspect) {
    await holdDirectoryChecks(page)
    try {
      await page.getByText(/正在核对权限目录/).waitFor()
      await inspect()
      await text(page, '正在核对权限目录，完成后可选择权限并保存。').waitFor()
      await name.press('Enter')
      assert.equal(await search.count(), 0)
      assert.equal(await point.count(), 0)
      assert.ok(await save.isDisabled())
    } finally {
      await resumeResponse(page)
    }
  }
  page.on('request', record)
  try {
    // When the viewport narrows, the fields above this button transition
    // from desktop to touch sizing. Even a stationary button can still
    // move once their padding starts changing. Settle before pressing.
    await create.hover({ trial: true })
    await page.waitForFunction(() => !document.getAnimations().some(a =>
      a instanceof CSSTransition && (a.pending || a.playState === 'running')))
    await ready.waitFor()
    await create.evaluate(el => el.scrollIntoView({ block: 'center', behavior: 'instant' }))
    const pos = await create.boundingBox()
    assert.ok(pos && pos.y >= 0 && pos.y + pos.height <= narrow.height)
    await page.mouse.move(pos.x + pos.width / 2, pos.y + pos.height / 2)
    await page.mouse.down()
    await duringRead(async () => {
      assert.ok(await submit.isDisabled())
      assert.ok(await create.isEnabled())
      // Keep the original press and verify its hit target before release.
      assert.ok(await create.evaluate((el, { x, y, width, height }) =>
        el.contains(document.elementFromPoint(x + width / 2, y + height / 2)), pos))
      await page.mouse.up()
      await name.fill('临时草稿')
    })
    await search.fill('actions.read')
    await point.check()
    await page.getByRole('button', { name: '保存角色', disabled: false }).waitFor()
    await duringRead(async () => assert.equal(await name.inputValue(), '临时草稿'))
    assert.equal(await search.inputValue(), 'actions.read')
    assert.ok(await point.isChecked())
    await button(page, '取消并返回授权组').press('Enter')
    await ready.waitFor()
    await text(page, '角色 v2 · 查看设备动作与业务回执').waitFor()
    await text(page, '资源范围 · 已选 1 / 100').waitFor()
    assert.equal(await field(page, '组名称').inputValue(), '灯光值班')
    assert.equal(await field(page, '结束时间').inputValue(), end)
    await checkGroupMembers(page, people)
    assert.deepEqual(writes, [])
  } finally {
    page.off('request', record)
  }
}

async function fromRole(browser) {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    const limited = await browser.newPage({ viewport: narrow })
    await observeDirectory(page)
    const errors = [], grants = []
    for (const p of [page, limited]) {
      p.on('pageerror', e => errors.push(e.name))
      p.on('request', r => {
        if (r.url() === url + '/api/v1/iam/groups') grants.push(r.postDataJSON())
      })
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'actions', 'projects')
    const maker = await member(admin, page, url, 'maker', '授权人员')
    const observer = await member(admin, limited, url, 'observer', '无资源读权')
    const one = await member(admin, await browser.newPage(), url, 'first', '甲班')
    const two = await member(admin, await browser.newPage(), url, 'second', '乙班')
    await assign(admin, url, maker.id, '资源维护和授权', ['iam.roles', 'iam.bindings', 'iam.members',
      'nodes.types', 'nodes.define', 'nodes.create', 'nodes.read', 'projects.create', 'projects.read'])
    await assign(admin, url, observer.id, '仅授权', ['iam.roles', 'iam.bindings'])
    const type = await api(page, url, 'nodes/types/publish', { definition: { name: '照明设备', kind: 'device',
      schema: { actions: [], events: [], properties: [] } } })
    const lamp = await api(page, url, 'nodes/save', { change: {
      action: 'create', name: '101 室主灯', typeId: type.id, version: type.version, endpoints: [],
    } })
    const scope = { project: 'inventory', environment: 'device', node: lamp.id, object: lamp.id }
    await api(page, url, 'projects/apply', { change: { action: 'create', name: '楼宇照明' } })
    for (const permission of ['projects.read', 'actions.read']) {
      await api(admin, url, 'iam/delegation', { memberId: maker.id, permission, scope: whole })
    }
    await api(admin, url, 'iam/roles', { name: '两个模块', permissions: ['projects.read', 'actions.read'] })
    await page.goto(url + route)
    await page.getByText(/模块未启用，请联系管理员启用/).first().waitFor()
    await page.getByText(/跨模块权限没有共同范围/).waitFor()
    await noOverflow(page)
    const click = name => button(page, name).click()
    await click('新建授权组')
    await field(page, '组名称').fill('灯光值班')
    await choose(page, '资源角色', '两个模块')
    await page.getByText(/跨模块权限没有共同范围/).waitFor()
    const people = ['甲班 · first', '乙班 · second']
    for (const name of people) await choose(page, '组成员', name)
    await page.keyboard.press('Escape')
    const end = '2099-04-02T09:00'
    await field(page, '结束时间').fill(end)
    const role = async name => {
      await click('创建资源角色并返回')
      await field(page, '角色名称').fill(name)
      await field(page, '搜索权限').fill('actions.read')
      await check(page, '查看设备动作与业务回执').check()
      await text(page, '匹配 1 个具体资源').waitFor()
      await noOverflow(page)
      await click('保存角色')
      await text(page, '新建资源角色已完成').waitFor()
      assert.equal(await page.getByRole('dialog').count(), 0)
      assert.equal(grants.length, 0)
      assert.equal(await field(page, '组名称').inputValue(), '灯光值班')
      assert.equal(await field(page, '结束时间').inputValue(), end)
    }
    const status = async enabled => {
      const row = (await api(admin, url, 'iam/members')).find(m => m.id === two.id)
      await api(admin, url, 'iam/members/status', { id: row.id, revision: row.revision, enabled })
    }
    // Both changes land after the role commit and before its response. A
    // matching ID alone must never select the later revision automatically.
    await page.route('**/api/v1/iam/changes/apply', async request => {
      const response = await request.fetch()
      assert.equal(response.status(), 200)
      const { roleId } = await response.json()
      await api(admin, url, 'iam/roles/update', { id: roleId, revision: 1, state: 'active', name: '已修订角色', permissions: ['actions.read'] })
      await status(false)
      await request.fulfill({ response })
    }, { times: 1 })
    await role('首个角色')
    await page.getByText(/角色修订已变化或不可用/).waitFor()
    const unavailable = page.getByText(/有成员已停用或不再可选/)
    await unavailable.waitFor()
    assert.ok(await button(page, '预览组授权').isDisabled())
    assert.equal(grants.length, 0)
    await status(true)
    await click('刷新角色和范围')
    await unavailable.waitFor({ state: 'hidden' })
    const addLamp = async () => {
      await box(page, '项目').evaluate(el => el.scrollIntoView({ block: 'center', behavior: 'instant' }))
      await choose(page, '项目', 'inventory')
      await choose(page, '环境', 'device')
      // There is one fixture lamp. The picker may also fill the final
      // coordinate when the node and the object are the same.
      for (const label of ['节点', '资源']) {
        if (await button(page, '添加范围').isEnabled()) break
        const picker = box(page, label)
        await picker.press('Enter')
        const id = await picker.getAttribute('aria-controls')
        const list = page.locator('.ant-select-dropdown:visible').filter({ has: page.locator('[id=' + JSON.stringify(id) + ']') })
        await list.getByText(/101 室主灯/).last().click()
      }
      await click('添加范围')
    }
    await choose(page, '资源角色', '已修订角色')
    await addLamp()
    await page.setViewportSize(narrow)
    await roleDraftDuringCheck(page, people, end)
    await role('单灯动作查看')
    await text(page, '角色 v1 · 查看设备动作与业务回执').waitFor()
    await text(page, '资源范围 · 已选 0 / 100').waitFor()
    assert.ok(await button(page, '预览组授权').isDisabled())
    assert.equal(grants.length, 0)
    // Return to the normal desktop before opening the resource pickers.
    // The role form and its pointer/keyboard checks have finished here.
    await page.setViewportSize({ width: 1440, height: 900 })
    await addLamp()
    await noOverflow(page)
    await click('预览组授权')
    const review = await settledDialog(page, { name: '新建授权组 · 核对影响' })
    await checkWhileReading(page, review, '确认提交', [...people, lamp.name], true)
    await changedTarget(page, review, lamp.id)
    await page.getByText(/已选资源的来源或修订已变化/).waitFor()
    assert.ok(await button(page, '预览组授权').isDisabled())
    assert.equal(await field(page, '组名称').inputValue(), '灯光值班')
    assert.equal(await field(page, '结束时间').inputValue(), end)
    assert.equal(grants.length, 0)
    const fresh = page.waitForResponse('**/iam/authorization')
    await click('刷新角色和范围')
    await fresh
    await click('预览组授权')
    await settledDialog(page, { name: '新建授权组 · 核对影响' })
    await checkWhileReading(page, review, '确认提交', [...people, lamp.name])
    await button(review, '确认提交').click()
    await text(page, '新建授权组已完成，已记录审计。').waitFor()
    const result = await api(page, url, 'iam/authorization')
    const created = result.roles.find(r => r.name === '单灯动作查看')
    const group = result.groups.find(g => g.name === '灯光值班')
    assert.equal(grants.length, 1)
    assert.equal(group.roleId, created.id)
    assert.equal(group.roleRevision, 1)
    assert.deepEqual(group.memberIds.toSorted(), [one.id, two.id].sort())
    assert.deepEqual(group.scopes, [scope])
    assert.ok(grants[0].confirmation.token)

    // Possession of a delegation envelope confers no resource read rights.
    await limited.goto(url + route)
    await limited.getByText(/本人没有可用的资源委派上限/).waitFor()
    assert.ok(await button(limited, '新建授权组').isDisabled())
    await api(admin, url, 'iam/delegation', { memberId: observer.id, permission: 'actions.read', scope, endsAt: Date.now() + 30 * 86400000 })
    await limited.reload()
    await button(limited, '新建授权组').click()
    await choose(limited, '资源角色', '单灯动作查看')
    await limited.getByText(/委派上限无法同时覆盖范围和有效期/).waitFor()
    await field(limited, '结束时间').fill(new Date(Date.now() + 3 * 86400000).toISOString().slice(0, 16))
    await limited.getByText(/可按范围编号核对/).waitFor()
    assert.doesNotMatch(await limited.locator('main').textContent(), /101 室主灯|匹配 \d+ 个具体资源/)
    assert.ok((await api(limited, url, 'iam/authorization')).targets.every(t => !t.name))
    await noOverflow(limited)
    assert.deepEqual(errors, [])
    await Promise.all([admin, page, limited].map(p => p.close()))
    console.log('Missing modules, disjoint roles, exact role return, member changes, two people, one lamp and hidden totals passed')
  }, run => run('setup-code'), 'complete')
}

export async function checkGroupStart(browser) {
  await noResources(browser)
  await fromRole(browser)
}
