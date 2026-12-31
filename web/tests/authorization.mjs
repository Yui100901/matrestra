import assert from 'node:assert/strict'
import { checkAssignmentReturn, checkAssignmentSearch, checkBoundAssignment } from './assignment-return.mjs'
import { launch, withHost } from './runtime.mjs'
import { auditMatches } from './audit-matches.mjs'
import { checkDefinitionFocus } from './role-definition.mjs'
import { observeDirectory, checkWhileReading, pauseResponse, resumeResponse, recheck, holdDirectoryChecks } from './authorization-checks.mjs'
import { whole, api, assign, bootstrap, member, enable, button, box, text, check, field, choose, noOverflow, settledDialog } from './live.mjs'

import { ScopeLabels, selectDimension, scopeKey } from '../src/features/authorization/scopeLabels.ts'

// Only the four saved coordinates identify a grant. Exercise even colliding
// abbreviations, a missing provider name, wildcard fallback and one-to-many.
{
  const a = { project: 'inventory', environment: 'device', node: 'n1', object: 'abcd1111111111uvwxyz' }
  const b = { ...a, object: 'abcd2222222222uvwxyz' }
  const target = (scope, name, module = 'actions') => ({ id: scope.object, module, scope, name })
  const first = target(a, '101 室灯')
  const second = target(b, '101 室灯')
  const records = [first, second, target(a, undefined, 'nodes')]
  const labels = new ScopeLabels(records)
  assert.equal(labels.choices.size, 2)
  assert.notEqual(scopeKey(a), scopeKey(b))
  assert.equal(labels.subject(a, ['actions.run', 'nodes.read']), undefined)
  assert.equal(labels.subject(a, ['nodes.read', 'actions.run']), undefined)
  assert.equal(labels.subject(a, ['actions.run']), first)
  assert.ok(labels.text(a, ['actions.run']).includes(a.object))
  assert.ok(labels.text(b, ['actions.run']).includes(b.object))
  assert.ok(labels.terms(a, ['actions.run']).includes('101室灯'))
  for (const scope of [a, { ...a, node: 'n2' }, { ...a, project: 'elsewhere' }, { ...a, environment: 'host' }, whole]) {
    assert.ok(!labels.terms(scope, ['nodes.read']).join('').includes('101'))
    if (scope !== a) assert.ok(!labels.text(scope, ['actions.run']).includes('101'))
  }
  assert.equal(selectDimension(b, 'node', 'n1', records).object, '')
  assert.deepEqual(selectDimension(b, 'node', 'n1', [first]), a)
  assert.equal(selectDimension(a, 'node', 'n1', [target({ ...a, object: '*' })]).object, '')
  assert.deepEqual(selectDimension(b, 'environment', 'new', records),
    { project: 'inventory', environment: 'new', node: '', object: '' })
}

const browser = await launch()
try {
  await withHost('dist', async (url, code) => {
    const admin = await browser.newPage({ viewport: { width: 1380, height: 950 } })
    const person = await browser.newPage({ viewport: { width: 320, height: 852 } })
    const second = await browser.newPage()
    const errors = []
    for (const page of [admin, person, second]) {
      page.setDefaultTimeout(30000)
      page.on('pageerror', e => { errors.push(e.name); console.error('Page error', e.name) })
    }
    const owner = await bootstrap(admin, url, code)
    await api(second, url, 'login', owner)
    const user = await member(admin, person, url)
    const twin = await member(admin, await browser.newPage(), url, 'other-reader', '协作成员')
    const dialog = admin.getByRole('dialog')
    const confirm = async () => {
      await settledDialog(admin)
      const [response] = await Promise.all([
        admin.waitForResponse(url + '/api/v1/iam/changes/apply'),
        button(dialog, '确认提交').click(),
      ])
      assert.equal(response.status(), 200, 'reviewed IAM change')
      await dialog.waitFor({ state: 'hidden' })
    }
    await observeDirectory(admin)
    await admin.goto(url + '/console/roles')
    await field(admin, '搜索角色').waitFor()
    assert.equal(await field(admin, '搜索权限').count(), 0)
    await button(admin, '新建角色').click()
    assert.ok(await check(admin, '查看项目日志').isDisabled())
    await button(admin, '取消编辑').click()
    await enable(admin, url, 'notes')
    await admin.reload()
    await button(admin, '新建角色').click()
    const longName = '项目协作'.repeat(14) + '只读'
    const name = field(admin, '角色名称')
    await name.fill(longName)
    const search = field(admin, '搜索权限')
    await search.fill('日志')
    const group = check(admin, '选择当前筛选的 notes')
    await group.press('Space')
    await search.fill('')
    assert.ok(await group.evaluate(el => el.indeterminate))
    assert.ok(await check(admin, '查看项目日志').isChecked())
    assert.ok(!await check(admin, '部署到测试环境').isChecked())
    await check(admin, '提交示例笔记').press('Space')
    await button(admin, '核对依赖').click()
    await button(dialog, '确认加入').click()
    assert.ok(await check(admin, '查看示例笔记').isChecked())
    await check(admin, '提交示例笔记').uncheck()
    await check(admin, '查看示例笔记').uncheck()
    await check(admin, '部署到测试环境').press('Space')
    await text(dialog, '高风险权限 · 部署到测试环境').waitFor()
    await button(dialog, '取消').click()
    assert.ok(!await check(admin, '部署到测试环境').isChecked())
    await dialog.waitFor({ state: 'hidden' })
    const other = admin.getByRole('complementary', { name: '角色列表' }).getByRole('button', { pressed: false }).first()
    await other.press('Enter')
    await button(dialog, '放弃并切换').waitFor()
    await button(dialog, '继续编辑').click()
    await dialog.waitFor({ state: 'hidden' })
    assert.equal(await name.inputValue(), longName)
    const grants = admin.getByRole('link', { name: '授权记录' })
    await grants.press('Enter')
    await button(dialog, '继续编辑').click()
    await dialog.waitFor({ state: 'hidden' })
    await admin.waitForFunction(() => document.activeElement?.textContent === '授权记录')
    assert.equal(await name.inputValue(), longName)
    const definitionCalls = []
    function observeChanges(r) {
      const path = new URL(r.url()).pathname
      if (r.method() === 'POST' && path.startsWith('/api/v1/iam/changes/')) definitionCalls.push(path.split('/').pop())
    }
    admin.on('request', observeChanges)
    const focusSave = async label => {
      const save = admin.getByRole('button', { name: label, exact: true, disabled: false })
      // A copied role has a long permission tree on a phone. Wait for
      // layout, directory checks and the scroll to settle before focusing
      // the off-screen save button. A trial click never submits the draft.
      await save.click({ trial: true })
      await save.focus()
      assert.ok(await save.evaluate(el => el === document.activeElement), label)
      return save
    }
    const saveDefinition = async (label, title) => {
      definitionCalls.length = 0
      const save = await focusSave(label)
      // A definition invalidates this session's directory. The host
      // closes the stream on "changed"; its next "ready" rechecks the
      // directory a second time. Finish both before editing again.
      const reconnected = admin.waitForResponse(url + '/api/v1/me/events').then(() =>
        admin.waitForResponse(url + '/api/v1/iam/authorization'))
      const [preview, response] = await Promise.all([
        admin.waitForResponse(url + '/api/v1/iam/changes/preview'),
        admin.waitForResponse(url + '/api/v1/iam/changes/apply'),
        save.press('Enter'),
        reconnected,
      ])
      assert.equal(preview.status(), 200)
      assert.equal(response.status(), 200)
      await button(admin, title).waitFor()
      await field(admin, '角色名称').waitFor({ state: 'hidden' })
      assert.equal(await dialog.count(), 0)
      assert.deepEqual(definitionCalls, ['preview', 'apply'])
      const { roleId } = await response.json()
      assert.equal(new URL(admin.url()).searchParams.get('role'), roleId)
      const directory = await api(admin, url, 'iam/authorization')
      assert.ok(!directory.bindings.some(b => b.roleId === roleId))
      return directory.roles.find(r => r.id === roleId)
    }
    // Saving an empty definition does not assign it to anyone. Changing
    // its permissions still needs a cancellable, revision-bound review.
    await check(admin, '查看项目日志').uncheck()
    const empty = await saveDefinition('保存角色', longName)
    assert.deepEqual(empty.permissions, [])
    await text(admin, '此角色尚未授予权限。').waitFor()
    assert.ok(await check(admin, '仅看已授予').isChecked())
    assert.equal(await text(admin, '未授予').count(), 0)
    await button(admin, '编辑').click()
    assert.ok(!await check(admin, '仅已选').isChecked())
    await check(admin, '查看项目日志').check()
    const submit = button(admin, '保存变更')
    const ready = await focusSave('保存变更')
    await ready.press('Enter')
    await settledDialog(admin)
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    await admin.waitForFunction(() => document.activeElement?.textContent === '保存变更')
    assert.deepEqual((await api(admin, url, 'iam/authorization')).roles.find(r => r.id === empty.id).permissions, [])
    // A refresh between pointerdown and pointerup disables Save. This
    // release must not preview, apply or schedule a deferred submission.
    await ready.hover()
    await admin.mouse.down()
    try {
      await holdDirectoryChecks(admin)
      assert.ok(await submit.isDisabled())
    } finally {
      await admin.mouse.up()
      await resumeResponse(admin)
    }
    await ready.waitFor()
    assert.equal(await dialog.count(), 0)
    assert.ok(await check(admin, '查看项目日志').isChecked())
    assert.deepEqual(definitionCalls, ['preview', 'apply', 'preview'])
    // Request a new preview from the enabled control. Only then change
    // the directory from the second session and check the stale review.
    const [again] = await Promise.all([
      admin.waitForResponse(url + '/api/v1/iam/changes/preview'),
      ready.press('Enter'),
    ])
    assert.equal(again.status(), 200)
    assert.deepEqual(definitionCalls, ['preview', 'apply', 'preview', 'preview'])
    await settledDialog(admin)
    await button(dialog, '确认提交').waitFor()
    await api(second, url, 'iam/roles', { name: '并发修订', permissions: [] })
    await dialog.getByText('授权记录已更新', { exact: false }).waitFor()
    assert.ok(await button(dialog, '确认提交').isDisabled())
    await button(dialog, '取消').click()
    assert.equal(await name.inputValue(), longName)
    await ready.press('Enter')
    await confirm()
    assert.deepEqual(definitionCalls, ['preview', 'apply', 'preview', 'preview', 'preview', 'apply'])
    await button(admin, longName).waitFor()
    const notes = admin.getByRole('group', { name: 'notes', exact: true })
    await text(notes, '已授予').waitFor()
    await notes.getByText('查看项目日志', { exact: false }).first().waitFor()
    assert.equal(await text(admin, '已授予').count(), 1)
    assert.equal(await text(admin, '未授予').count(), 0)
    await admin.setViewportSize({ width: 390, height: 844 })
    await search.fill('无此权限')
    await text(admin, '没有匹配当前筛选的权限。').waitFor()
    await button(admin, '查看全部权限').press('Enter')
    assert.equal(await search.inputValue(), '')
    await text(notes, '未授予').first().waitFor()
    await noOverflow(admin)
    const directoryPath = '**/api/v1/iam/authorization'
    // A delayed ready notification can trigger an extra directory read.
    // Keep the outage in effect until the user actually presses Retry.
    const unavailable = async route => await admin.evaluate(() => window.directoryRetry)
      ? route.continue() : route.fulfill({ status: 503, json: { code: 'unavailable' } })
    await admin.route(directoryPath, unavailable)
    await recheck(admin)
    await text(admin, '权限目录读取失败，请重试后核对已授予权限。').waitFor()
    assert.equal(await text(admin, '此角色尚未授予权限。').count(), 0)
    const retry = button(admin, '重试')
    // Listen through replacements. Only the user's actual Retry click
    // should restore access, never a background directory check.
    await admin.evaluate(() => {
      function recover(event) {
        if (event.target.closest('button')?.textContent?.replace(/\s/g, '') !== '重试') return
        window.directoryRetry = true
        document.removeEventListener('click', recover, true)
      }
      document.addEventListener('click', recover, true)
    })
    // A ready notification during the outage replaces the Retry button.
    // Hold only the second read until its checking state has rendered.
    const release = Promise.withResolvers()
    await admin.route(directoryPath, async route => {
      await release.promise
      await route.fallback()
    }, { times: 1 })
    try {
      await Promise.all([admin.waitForRequest(directoryPath), recheck(admin)])
      await retry.waitFor({ state: 'hidden' })
    } finally {
      release.resolve()
    }
    await text(admin, '权限目录读取失败，请重试后核对已授予权限。').waitFor()
    await retry.click()
    assert.equal(await admin.evaluate(() => window.directoryRetry), true, 'Retry must end the simulated outage')
    await text(notes, '已授予').waitFor()
    // Only the directory outage routes are installed here. Removing the
    // last interceptor forwards pending reads, including ones still waiting
    // for directoryRetry. Let those callbacks handle their own routes first.
    await admin.unrouteAll({ behavior: 'wait' })
    await admin.setViewportSize({ width: 320, height: 880 })
    await noOverflow(admin)
    await button(admin, '测试部署员').click()
    assert.ok(await check(admin, '仅看已授予').isChecked())
    await button(admin, '复制').click()
    // The read-only and copy trees share this label. Wait for the new
    // draft before comparing its initial filter to the previous view.
    await text(admin, '复制自 测试部署员，保存后可单独编辑').waitFor()
    assert.ok(!await check(admin, '仅看已授予').isChecked())
    await name.fill('受限部署')
    await noOverflow(admin)
    const copy = await saveDefinition('保存角色', '受限部署')
    await button(admin, '编辑').click()
    await name.fill('项目测试部署')
    const renamed = await saveDefinition('保存变更', '项目测试部署')
    admin.off('request', observeChanges)
    assert.equal(renamed.id, copy.id)
    assert.deepEqual(renamed.permissions, copy.permissions)
    console.log('Role creation, copy, rename, filtered keyboard selection, focus and two-session stale preview passed')

    await checkDefinitionFocus(admin)
    await admin.goto(url + '/console/grants')
    await button(admin, '分配角色').click()
    const assignment = admin.getByRole('region', { name: '分配角色', exact: true })
    assert.equal(new URL(admin.url()).searchParams.get('create'), '1')
    assert.equal(await admin.getByRole('dialog').count(), 0)
    await field(assignment, '开始时间').fill('2031-01-01T12:00')
    await admin.keyboard.press('Escape')
    const discardGrant = admin.getByRole('dialog', { name: '离开前处理未保存的修改' })
    await button(discardGrant, '放弃分配').click()
    await discardGrant.waitFor({ state: 'hidden' })
    await assignment.waitFor({ state: 'hidden' })
    await admin.waitForFunction(() => document.activeElement?.textContent === '分配角色')
    await checkAssignmentReturn(admin, '分配角色')
    async function grant(role, project, node, resource) {
      await button(admin, '分配角色').click()
      assert.equal(await field(assignment, '开始时间').inputValue(), '')
      if (project === 'A') await checkAssignmentSearch(admin, '成员', '协作成员 · reader', '预览授权')
      await choose(admin, '成员', '协作成员 · reader')
      if (project === 'B') await checkAssignmentSearch(admin, '角色', role, '预览授权')
      await choose(admin, '角色', role)
      if (project === 'A') {
        await choose(admin, '项目', 'B')
        await choose(admin, '环境', 'test')
        await choose(admin, '节点', 'B1')
        await choose(admin, '资源', 'beta')
        await choose(admin, '项目', 'A')
        assert.ok(await box(admin, '节点').isDisabled())
        assert.ok(await button(admin, '预览授权').isDisabled())
      } else await choose(admin, '项目', project)
      await choose(admin, '环境', 'test')
      await choose(admin, '节点', node)
      await choose(admin, '资源', resource)
      await noOverflow(admin)
      async function review() {
        await button(assignment, '预览授权').click()
        const impact = await settledDialog(admin, { name: '分配角色 · 核对影响', exact: true })
        await text(impact.locator('summary'), [project, 'test', node, resource].join(' / ')).waitFor()
        return impact
      }
      const impact = await review()
      if (project === 'A') {
        await checkWhileReading(admin, impact, '确认提交', '协作成员 · reader')
        await button(impact, '取消').click()
        await impact.waitFor({ state: 'hidden' })
        await assignment.waitFor()
        await admin.waitForFunction(() => document.activeElement?.textContent === '预览授权')
        assert.ok(await button(assignment, '预览授权').isEnabled())
        await review()
      }
      await confirm()
      await admin.getByRole('group', { name: '协作成员 · ' + role, exact: true }).waitFor()
    }
    await grant('项目测试部署', 'A', 'A1', 'alpha')
    await grant(longName, 'B', 'B1', 'beta')
    for (const name of ['reader', '协作成员']) {
      await field(admin, '搜索授权').fill(name)
      // A directory recheck temporarily hides all rows. Read both grants
      // in one render, including the account and the two distinct roles.
      const results = await admin.waitForFunction(value => {
        if (document.querySelector('input[aria-label="搜索授权"]')?.value !== value) return
        const rows = Array.from(document.querySelectorAll('[data-list-row]'),
          row => [row.getAttribute('aria-label'), row.innerText.includes('账号 reader')])
        if (rows.length) return rows.sort()
      }, name)
      assert.deepEqual(await results.jsonValue(),
        ['项目测试部署', longName].map(role => ['协作成员 · ' + role, true]).sort())
      await results.dispose()
    }
    await noOverflow(admin)
    const alpha = 'A / test / A1 / alpha'
    const beta = 'B / test / B1 / beta'
    // A same-named person, another role and another module must not
    // displace the selected member, binding or four-dimensional resource.
    const snapshot = await api(admin, url, 'iam/authorization')
    const roleId = snapshot.roles.find(r => r.name === '项目测试部署').id
    const binding = snapshot.bindings.find(b => b.memberId === user.id && b.roleId === roleId)
    const alphaTarget = snapshot.targets.find(t => t.module === 'notes' && t.scope.object === 'alpha')
    await admin.goto(url + '/console/grants?role=' + roleId)
    await text(admin, '授权明细 · 1').waitFor()
    await choose(admin, '筛选成员', '协作成员 · reader')
    await choose(admin, '筛选资源', 'notes · ' + beta)
    await text(admin, '授权明细 · 0').waitFor()
    await choose(admin, '筛选资源', 'notes · ' + alpha)
    const selectedRow = admin.locator('[data-list-row="' + binding.id + '"]')
    await selectedRow.getByRole('link', { name: '查看详情' }).click()
    assert.equal(new URL(admin.url()).searchParams.get('binding'), binding.id)
    await admin.reload()
    await text(admin, '授权详情').waitFor()
    await noOverflow(admin)
    await admin.getByRole('link', { name: '查看角色', exact: true }).click()
    assert.equal(new URL(admin.url()).searchParams.get('role'), roleId)
    await admin.getByRole('link', { name: '查看角色授权', exact: true }).click()
    await text(admin, '授权明细 · 1').waitFor()
    await selectedRow.waitFor()
    await choose(admin, '筛选成员', '协作成员 · reader')
    await choose(admin, '筛选资源', 'notes · ' + alpha)
    await admin.getByRole('link', { name: '试算此成员', exact: true }).click()
    const resource = new URL(admin.url()).searchParams
    assert.equal(resource.get('member'), user.id)
    assert.equal(resource.get('module'), 'notes')
    assert.equal(resource.get('target'), alphaTarget.id)
    await button(admin, '试算权限').click()
    await text(admin, '部署到测试环境').waitFor()
    assert.equal(await text(admin, beta).count(), 0)

    // A query started before a directory recheck cannot repopulate its
    // previous result. The member and resource remain available to retry.
    await pauseResponse(admin, '/iam/effective-permissions/preview')
    await button(admin, '试算权限').click()
    await admin.waitForFunction(() => !!window.finishInspection)
    const renewed = admin.waitForResponse('**/api/v1/iam/authorization')
    await recheck(admin)
    await renewed
    await button(admin, '试算权限').waitFor()
    await resumeResponse(admin)
    assert.equal(await field(admin, '筛选有效权限').count(), 0)
    assert.ok(await button(admin, '试算权限').isEnabled())
    await button(admin, '试算权限').click()
    await text(admin, '部署到测试环境').waitFor()
    await admin.goBack()
    await text(admin, '授权明细 · 1').waitFor()
    await selectedRow.waitFor()
    await checkBoundAssignment(admin, '分配角色')
    await button(admin, '分配角色').click()
    await text(assignment.locator('summary'), alpha).waitFor()
    const pinned = new URL(admin.url()).searchParams
    assert.equal(pinned.get('member'), user.id)
    assert.equal(pinned.get('role'), roleId)
    assert.equal(pinned.get('target'), alphaTarget.id)
    await admin.reload()
    await text(assignment.locator('summary'), alpha).waitFor()
    assert.equal(await check(admin, '授予全空间范围（包括未来资源）').count(), 0)
    await button(assignment, '取消分配').click()
    await selectedRow.waitFor()
    await admin.goto(url + '/console/grants?role=' + roleId + '&role=' + roleId)
    await text(admin, '该角色不可用，请重新选择').waitFor()
    assert.ok(await button(admin, '分配角色').isDisabled())
    assert.equal(await admin.locator('[data-list-row]').count(), 0)
    await admin.goto(url + '/console/grants?binding=missing')
    await text(admin, '该授权记录不可用，请重新选择').waitFor()
    assert.equal(await button(admin, '撤回').count(), 0)
    await admin.goto(url + '/console/effective?member=' + user.id + '&module=notes')
    await text(admin, '原资源不可用，请重新选择').waitFor()
    assert.ok(await button(admin, '试算权限').isDisabled())
    await admin.goto(url + '/console/members')
    await field(admin, '搜索成员').fill('协作成员')
    await text(admin, '成员列表 · 2').waitFor()
    await noOverflow(admin)
    await field(admin, '搜索成员').fill('other-reader')
    await admin.getByRole('link', { name: '查看授权', exact: true }).click()
    await text(admin, '授权明细 · 0').waitFor()
    assert.equal(new URL(admin.url()).searchParams.get('member'), twin.id)
    await admin.goBack()
    await text(admin, '成员列表 · 1').waitFor()
    assert.equal(await field(admin, '搜索成员').inputValue(), 'other-reader')
    await field(admin, '搜索成员').fill(user.id)
    await admin.getByRole('link', { name: '查看授权', exact: true }).click()
    await text(admin, '授权明细 · 2').waitFor()
    await noOverflow(admin)
    assert.equal(new URL(admin.url()).searchParams.get('member'), user.id)
    await admin.getByRole('link', { name: '试算此成员', exact: true }).click()
    assert.equal(new URL(admin.url()).searchParams.get('member'), user.id)
    await button(admin, '试算权限').click()
    await text(admin, alpha).waitFor()
    await text(admin, beta).waitFor()
    await noOverflow(admin)
    await admin.goto(url + '/console/effective?member=unknown')
    await text(admin, '该成员不可用，请重新选择').waitFor()
    assert.ok(await button(admin, '试算权限').isDisabled())
    await admin.goto(url + '/console/effective')
    await choose(admin, '查询资源', 'notes · ' + alpha)
    await button(admin, '试算权限').click()
    await text(admin, '部署到测试环境').waitFor()
    assert.equal(await text(admin, beta).count(), 0)

    // Whole-space coverage does not turn a module's space permissions
    // into object permissions. A wildcard object action does match alpha.
    await assign(admin, url, twin.id, '空间笔记阅读', ['notes.read'])
    await admin.goto(url + '/console/grants?member=' + twin.id)
    await text(admin, '授权明细 · 1').waitFor()
    await choose(admin, '筛选资源', 'notes · ' + alpha)
    await text(admin, '授权明细 · 0').waitFor()
    const logs = await assign(admin, url, twin.id, '全部项目日志', ['notes.logs'])
    await text(admin, '授权明细 · 1').waitFor()
    await admin.locator('[data-list-row="' + logs.id + '"]').waitFor()
    await person.goto(url + '/console/roles')
    await text(person, '没有访问权限').waitFor()
    await person.goto(url + '/console/capabilities')
    await text(person, alpha).waitFor()
    await text(person, beta).waitFor()
    for (const term of ['部署到测试环境', 'notes.deploy']) {
      await field(person, '筛选有效权限').fill(term)
      await text(person, alpha).waitFor()
      assert.equal(await text(person, beta).count(), 0)
    }
    await field(person, '筛选有效权限').fill('')
    const target = (await api(person, url, 'me/capabilities')).objects.find(o => o.scope.project === 'B')
    await field(person, '筛选有效权限').fill(target.id)
    await text(person, beta).waitFor()
    assert.equal(await text(person, alpha).count(), 0)
    await field(person, '筛选有效权限').fill('')
    assert.equal(await person.getByRole('link', { name: '查看授权' }).count(), 0)
    await api(person, url, 'objects/deploy', { module: target.module, id: target.id }, 403)
    await api(person, url, 'iam/effective-permissions/preview', { memberId: user.id }, 403)
    await noOverflow(person)
    await admin.goto(url + '/console/grants')
    await button(admin.getByRole('group', { name: '协作成员 · 项目测试部署' }), '撤回').click()
    await dialog.getByText(longName, { exact: false }).waitFor()
    await confirm()
    await text(person, alpha).waitFor({ state: 'detached' })
    await text(person, beta).waitFor()
    assert.equal(await text(person, alpha).count(), 0)
    await api(person, url, 'iam/audit/search', {}, 403)
    const audit = await assign(admin, url, user.id, '审计只读', ['platform.audit'])
    await person.goto(url + '/console/audit')
    const find = async q => {
      const pending = person.waitForResponse(r => r.url().endsWith('/iam/audit/search') && r.request().postDataJSON().query !== '')
      await field(person, '查找记录').fill(q)
      const result = await (await pending).json()
      return result.items
    }
    const byLabel = await find('登录')
    assert.ok(byLabel.length >= 2 && byLabel.every(v => v.action === 'account.login'))
    assert.deepEqual(await find('login'), byLabel)
    await person.getByRole('article', { name: 'account.login' }).first().waitFor()
    await button(person, '更多筛选').click()
    await choose(person, '查找范围', '仅主体')
    await text(person, '第 1 页 · 本页 0 条').waitFor()
    const mine = await find(user.id)
    assert.ok(mine.length && mine.every(v => v.subject === user.id))
    const byHandle = await find(user.handle)
    assert.deepEqual(byHandle, mine)
    await field(person, '开始时间').fill('2025-01-01T09:00')
    await field(person, '结束时间').fill('2099-01-01T09:00')
    await choose(person, '执行结果', '成功')
    const resumed = person.waitForRequest(req => req.url().endsWith('/iam/audit/search') && req.postDataJSON().query === user.handle)
    await person.reload()
    const restored = (await resumed).postDataJSON()
    assert.equal(restored.field, 'subject')
    assert.equal(restored.category, 'people')
    assert.equal(restored.outcome, 'ok')
    assert.equal(restored.start, await person.evaluate(() => Date.parse('2025-01-01T09:00')))
    assert.equal(restored.end, await person.evaluate(() => Date.parse('2099-01-01T09:00')))
    assert.equal(restored.before, '')
    assert.equal(new URL(person.url()).search, '')
    assert.deepEqual(await person.evaluate(() => Object.keys(history.state)), ['visit'])
    await field(person, '开始时间').fill('2025-01-02T09:00')
    await field(person, '结束时间').fill('2025-01-01T09:00')
    await text(person, '请选择有效的时间范围，结束时间须晚于开始时间').waitFor()
    await noOverflow(person)
    await button(person, '清除筛选').click()
    await person.getByRole('article', { name: 'account.login' }).first().waitFor()
    await person.reload()
    await person.getByRole('article', { name: 'account.login' }).first().waitFor()
    assert.equal(await field(person, '查找记录').inputValue(), '')
    await noOverflow(person)
    await api(admin, url, 'iam/bindings/revoke', { id: audit.id, revision: audit.revision })
    await text(person, '没有访问权限').waitFor()
    assert.equal(await person.getByRole('article').count(), 0)
    await assign(admin, url, user.id, '受限设计员', ['iam.roles'])
    const delegate = permission => api(admin, url, 'iam/delegation', { memberId: user.id, permission, scope: whole })
    await delegate('notes.write')
    await person.goto(url + '/console/roles')
    await button(person, '新建角色').click()
    await field(person, '角色名称').fill('检查前置上限')
    await field(person, '搜索权限').fill('notes.')
    await text(person, '不可委派 · 前置权限不可委派 · notes.read').waitFor()
    const write = check(person, '提交示例笔记')
    assert.ok(await write.isDisabled())
    assert.ok(await check(person, '选择当前筛选的 notes').isDisabled())
    await person.getByText(/项当前不可委派 · 查看处理方法/).click()
    await person.getByText(/逐项运行 adopt-permission/).waitFor()
    await noOverflow(person)
    const allowed = await delegate('notes.read')
    await write.check()
    await button(person, '核对依赖').click()
    await button(person.getByRole('dialog'), '确认加入').click()
    assert.ok(await check(person, '查看示例笔记').isChecked())
    assert.ok(await button(person, '保存角色').isEnabled())
    await api(admin, url, 'iam/delegation/revoke', { id: allowed.id, revision: allowed.revision })
    await text(person, '当前账号无法委派角色中的部分权限').waitFor()
    assert.ok(await button(person, '保存角色').isDisabled())
    assert.ok(await write.isChecked())
    await check(person, '仅已选').check()
    const selected = person.getByRole('group', { name: 'notes', exact: true })
    await text(selected, '匹配 2 · 可选 0 · 已选 2 · 不可委派 2').waitFor()
    assert.ok(await check(person, '选择当前筛选的 notes').isDisabled())
    await noOverflow(person)
    await button(person, '取消编辑').click()
    assert.deepEqual(errors, [])
    console.log('Live grants, scope cascade, bidirectional preview, direct denial and selective revocation at 320px passed')
  }, run => run('setup-code'), 'lab_full')
  await auditMatches(browser)
} finally {
  await browser.close()
}
