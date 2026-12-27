import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, choose, enable, field, member, noOverflow, text, whole } from './live.mjs'
import { pauseResponse, resumeResponse } from './authorization-checks.mjs'

const preview = 'iam/effective-permissions/preview'
const expired = '试算结果已过期，请重新试算'
const browser = await launch()
try {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes')
    const context = await browser.newContext({ viewport: { width: 390, height: 844 } })
    const [query, detail, late] = await Promise.all([context.newPage(), context.newPage(), context.newPage()])
    const modules = await browser.newPage()
    const actor = await member(admin, query, url, 'time-inspector', '试算员')
    const maintainer = await member(admin, modules, url, 'time-maintainer', '模块复核员')
    const target = await member(admin, await browser.newPage(), url, 'time-target', '临时成员')
    const points = ['iam.members', 'iam.effective_read']
    await assign(admin, url, actor.id, '成员试算', points)
    await assign(admin, url, maintainer.id, '模块自检与试算', [...points, 'platform.modules'])
    await api(query, url, 'iam/authorization', undefined, 403)
    const unexpected = []
    const counts = new Map()
    for (const page of [query, detail, late, modules]) {
      page.on('pageerror', err => unexpected.push(err.name))
      page.on('request', req => {
        const path = new URL(req.url()).pathname
        if (path === '/api/v1/iam/authorization' ||
          path === '/api/v1/iam/authorization/view' && req.postDataJSON().page !== 'effective') unexpected.push(path)
        if (path === '/api/v1/' + preview) counts.set(page, (counts.get(page) ?? 0) + 1)
      })
    }

    // No writes or session changes after this grant. All four pages must
    // invalidate based on the visible permissions, without a grant directory.
    const role = await api(admin, url, 'iam/roles', { name: '短期导入', permissions: ['nodes.types', 'nodes.create', 'nodes.import'] })
    const endsAt = Date.now() + 18000
    const binding = await api(admin, url, 'iam/bindings', {
      memberId: target.id, roleId: role.id, roleRevision: role.revision, scopes: [whole], endsAt,
    })
    const [row] = await api(query, url, preview, { memberId: target.id })
    assert.equal(row.spaceValidUntil, endsAt)
    assert.deepEqual(row.objects, [])
    for (const key of [binding.id, role.id, role.name]) assert.ok(!JSON.stringify(row).includes(key))
    const path = url + '/console/effective?member=' + target.id
    await Promise.all([query.goto(path), late.goto(path), detail.goto(url + '/console/members?member=' + target.id),
      modules.goto(url + '/console/modules')])
    await button(query, '试算权限').click()
    await text(query, 'nodes.import').waitFor()
    const active = text(detail, '空间权限 3 项 · 可见资源 0 项')
    await active.waitFor()
    await text(detail, '展开权限与来源').click()
    await text(detail, 'nodes.import').waitFor()
    await field(modules, '查找模块').fill('表格导入')
    await button(modules.getByRole('group', { name: 'nodes', exact: true }), '查看自检').click()
    await choose(modules, '核对成员', '临时成员 · time-target')
    const check = modules.getByRole('article', { name: '表格导入新增节点' })
    await check.getByText(/所选成员业务权限 · 可用/).waitFor()

    // Hold one initial preview and one superseded detail refresh until
    // after expiry. Return the second detail refresh normally.
    for (const [page, label] of [[late, '试算权限'], [detail, '重新核对']]) {
      await pauseResponse(page, '/' + preview)
      await button(page, label).click()
      await page.waitForFunction(() => !!window.finishInspection)
    }
    await button(detail, '重新核对').click()
    await active.waitFor()
    assert.ok(Date.now() < endsAt)
    const seen = new Map(counts)
    await text(query, expired).waitFor()
    const empty = text(detail, '空间权限 0 项 · 可见资源 0 项')
    await empty.waitFor()
    await check.getByText(/所选成员业务权限 · 尚未授权/).waitFor()
    await resumeResponse(late)
    await resumeResponse(detail)
    await text(late, expired).waitFor()
    await empty.waitFor()
    for (const page of [query, late, detail]) {
      assert.equal(await text(page, 'nodes.import').count(), 0)
      await noOverflow(page)
    }
    for (const page of [query, late]) assert.equal(counts.get(page), seen.get(page))
    for (const page of [detail, modules]) assert.equal(counts.get(page), seen.get(page) + 1)
    // Replaying the same stale snapshot must neither restore its rights
    // nor start a retry loop. A later manual refresh can still succeed.
    const before = counts.get(detail)
    await detail.route('**/api/v1/' + preview, route => route.fulfill({ json: [row] }), { times: 1 })
    await button(detail, '重新核对').click()
    const stale = text(detail, '试算结果已过期，请重新核对')
    await stale.waitFor()
    await button(query, '试算权限').click()
    await query.getByText(/空间权限 0 项 · 资源授权 0 项/).waitFor()
    assert.ok(await stale.isVisible())
    assert.equal(counts.get(detail), before + 1)
    await button(detail, '重新核对').click()
    await empty.waitFor()
    assert.deepEqual(unexpected, [])
    console.log('Timed space permissions cleared on query, member and module pages, including delayed responses')
  }, run => run('setup-code'), 'complete')
} finally {
  await browser.close()
}
