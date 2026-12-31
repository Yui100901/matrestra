import assert from 'node:assert/strict'
import { delegationFilters } from './delegation-filters.mjs'
import { revokeName } from './authorization-scopes.mjs'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check, enable, field, member, noOverflow, text } from './live.mjs'

const browser = await launch()
try {
  await withHost('dist-complete', async (url, code) => {
    const admin = await (await browser.newContext()).newPage()
    const page = await browser.newPage({ viewport: { width: 360, height: 850 } })
    const trial = await browser.newPage()
    for (const tab of [page, trial]) tab.setDefaultTimeout(12000)
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'identity', 'telemetry', 'events',
      'notices', 'actions', 'services', 'logs', 'ops')
    const who = await member(admin, page, url, 'operator', '灯光维护')
    const inspector = await member(admin, trial, url, 'inspector', '权限复核')
    const reads = ['nodes', 'identity', 'ssh', 'telemetry', 'events', 'ops', 'notices', 'actions', 'catalog'].map(k => k + '.read')
    const operator = await assign(admin, url, who.id, '三灯维护', [...reads, 'nodes.types', 'nodes.define', 'nodes.create',
      'catalog.docs', 'catalog.docs_edit', 'catalog.edit', 'catalog.export'])
    await assign(admin, url, inspector.id, '试算人员', ['iam.members', 'iam.roles', 'iam.bindings'])
    const type = await api(page, url, 'nodes/types/publish', { definition: { name: '调光灯', kind: 'device',
      schema: { properties: [], actions: [], events: [] } } })
    const lamp = name => api(page, url, 'nodes/save', { change: { action: 'create', typeId: type.id, version: 1, name, endpoints: [] } })
    const left = await lamp('101 室左侧灯')
    await lamp('101 室右侧灯')
    await lamp('102 室左侧灯')
    const mine = await api(page, url, 'me/capabilities')
    const group = mine.objects.filter(v => v.id === left.id)
    assert.equal(group.length, 9)
    assert.equal(group.find(v => v.module === 'catalog').actions.length, 5)
    async function compare(tab) {
      const search = field(tab, '筛选有效权限')
      let expected
      for (const word of [left.id, left.name, '101室左侧灯', '101　室左侧灯']) {
        await search.fill(word)
        const main = await tab.locator('main').innerText()
        assert.match(main, /资源授权 9 项/)
        const lines = main.split('\n').filter(v => v.includes('来源 ') || /^[a-z]+\.[a-z_]+$/.test(v))
        if (expected) assert.deepEqual(lines, expected)
        expected = lines
        for (const v of group) {
          for (const source of v.sources) {
            assert.ok(main.includes(source.permission))
            assert.ok(main.includes(source.bindingId))
          }
        }
      }
      await search.fill('101室左侧灯 调光')
      await text(tab, 'actions.read').waitFor()
      assert.equal(await text(tab, 'catalog.read').count(), 0)
      await noOverflow(tab)
    }
    await page.goto(url + '/console/capabilities')
    const nodes = page.locator('[data-permission-module="nodes"]')
    const summary = nodes.locator(':scope > summary')
    await summary.waitFor()
    assert.equal(await nodes.count(), 1)
    assert.match(await summary.innerText(), /空间权限 .*3 个对象/)
    if (!await nodes.evaluate(el => el.open)) await summary.press('Enter')
    await noOverflow(page)
    await compare(page)
    const scope = group[0].scope
    for (const permission of reads) await api(admin, url, 'iam/delegation', { memberId: inspector.id, permission, scope })
    const preview = () => api(trial, url, 'iam/effective-permissions/preview', { memberId: who.id })
    const unnamed = async () => {
      const [row] = await preview()
      assert.equal(row.objects.length, 9)
      assert.ok(row.objects.every(v => !v.name && v.id === left.id))
      assert.ok((await api(trial, url, 'iam/authorization')).targets.every(t => !t.name))
    }
    await unnamed()
    const access = await assign(admin, url, inspector.id, '仅查看左灯', ['nodes.read'], scope)
    const [named] = await preview()
    assert.deepEqual(named.objects, group)
    assert.ok(named.objects.every(v => v.name === left.name))
    await trial.goto(url + '/console/effective?member=' + who.id)
    await button(trial, '试算权限').click()
    await compare(trial)
    const picker = trial.getByRole('combobox', { name: '查询资源' })
    await picker.fill('101室左侧灯 catalog')
    await trial.locator('.ant-select-dropdown:visible').getByText(/101 室左侧灯 · 资源目录 · catalog/).last().click()
    await button(trial, '试算权限').click()
    await text(trial, 'catalog.export').waitFor()
    await revokeName(admin, trial, url, access, left)
    await unnamed()
    await trial.goto(url + '/console/effective?member=' + who.id)
    await button(trial, '试算权限').click()
    await field(trial, '筛选有效权限').fill(left.id)
    await text(trial, 'catalog.export').waitFor()
    assert.ok(!(await trial.locator('main').innerText()).includes(left.name))
    const twin = await lamp(left.name)
    await page.reload()
    await field(page, '筛选有效权限').fill('101室左侧灯')
    await page.getByText(/资源授权 18 项/).waitFor()
    for (const v of [twin, left]) assert.equal(await text(page, v.id).count(), 9)
    console.log('Nine permission groups per lamp, source IDs, compact names, duplicate names and inspector revocation passed')
    const roles = url + '/console/roles'
    for (const value of ['missing', operator.roleId + '&role=' + operator.roleId]) {
      await admin.goto(roles + '?role=' + value)
      await admin.getByText(/角色不可用，请重新选择/).waitFor()
      assert.equal(await field(admin, '搜索权限').count(), 0)
      assert.equal(await button(admin, '编辑').count(), 0)
    }
    await admin.goto(roles)
    const filter = field(admin, '搜索角色')
    await filter.fill('三灯维护')
    await button(admin, '三灯维护').press('Enter')
    await field(admin, '搜索权限').waitFor()
    assert.equal(new URL(admin.url()).searchParams.get('role'), operator.roleId)
    const grants = admin.getByRole('link', { name: '查看角色授权', exact: true })
    assert.equal(await grants.getAttribute('href'), '/console/grants?role=' + operator.roleId)
    for (const label of ['编辑', '复制']) {
      await button(admin, label).press('Enter')
      await button(admin, '取消编辑').press('Enter')
      assert.ok(await button(admin, label).evaluate(el => document.activeElement === el))
    }
    await button(admin, '全部角色').click()
    await button(admin, '三灯维护').waitFor()
    assert.equal(await filter.inputValue(), '三灯维护')
    assert.ok(await button(admin, '三灯维护').evaluate(el => document.activeElement === el))
    await button(admin, '新建角色').click()
    const query = field(admin, '搜索权限')
    const action = check(admin, '查看设备动作与业务回执')
    for (const phrase of ['动作 回执', '  回执　动作  ', '预检 ACTIONS.read', 'actions.read']) {
      await query.fill(phrase)
      await action.waitFor()
      assert.ok(!await action.isChecked())
    }
    assert.equal(await check(admin, '向单台设备发送动作').count(), 0)
    await query.fill('回执 无此权限')
    assert.equal(await action.count(), 0)
    await query.fill('CATALOG.DOCS')
    await check(admin, '查看资源资料及下载附件').waitFor()
    assert.equal(await check(admin, '维护资源资料及版本引用').count(), 0)
    assert.ok(!new URL(admin.url()).search.includes('CATALOG'))
    await button(admin, '取消编辑').click()
    console.log('Permission terms intersect across names, descriptions and IDs, with exact ID precedence')
    await delegationFilters(admin, trial, url, inspector, scope)
  }, run => run('setup-code'), 'complete')
} finally {
  await browser.close()
}
