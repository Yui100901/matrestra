import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, button, choose, field, member, noOverflow, secret, text } from './live.mjs'
import { fixtures } from './navigation-cases.mjs'
import { adminPoints, commands, product, scope } from './commerce.mjs'

// Use real, independently scoped results. A catalog-only node reader can see
// its authorized profile, while a license reader need not see product names.
async function seed(browser, url, runtime, page) {
  const admin = await browser.newPage()
  const { server, service } = await fixtures(admin, url, runtime)
  const node = await api(admin, url, 'nodes/save', { change: { action: 'create',
    name: service.name, typeId: server.typeId, version: server.version, endpoints: [] } })
  const catalog = await api(admin, url, 'catalog/search', {})
  const project = await api(admin, url, 'projects/apply', { change: { action: 'create', name: service.name } })
  const machine = await api(admin, url, 'iam/members', { handle: 'display', displayName: '展台', kind: 'application' })
  const registration = { name: '大屏控制端', kind: 'machine', machineId: machine.id }
  const { application } = await api(admin, url, 'clients/apply', { change: { action: 'register', registration } })

  const writer = await browser.newPage()
  const creator = await member(admin, writer, url, 'searchowner', '登记人员', 'default')
  await assign(admin, url, creator.id, '产品登记', adminPoints)
  const save = commands(writer, url, creator.password)
  const p = await product(save, '展台播放器')
  await save('products', { action: 'draft', id: p.id, label: '7.3', revision: p.revision })
  const [version] = (await api(writer, url, 'products/detail', { id: p.id })).releases
  const license = await save('licenses', { action: 'issue', productId: p.id, requestId: secret(), count: 1,
    terms: { durationSeconds: 3600, bindingLimit: 1, seatLimit: 1, entitlements: ['pro'] } })
  const user = await member(admin, page, url, 'searchviewer', '检索只读', 'default')
  const allow = (name, permission, target) => assign(admin, url, user.id, name, [permission], target)
  await allow('查看服务', 'services.read')
  await allow('查看项目', 'projects.read')
  await allow('查看应用', 'clients.read')
  await allow('查看目录记录', 'catalog.read', catalog.items.find(v => v.id === node.id).scope)
  const products = await allow('指定产品', 'products.read', scope(p.id))
  const licenses = await allow('指定许可', 'licenses.read', scope(p.id))
  await writer.close()
  return { admin, node, project, service, application, p, version, license: license.ids[0], products, licenses }
}

const browser = await launch()
try {
  await withHost('dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 320, height: 760 } })
    page.setDefaultTimeout(15000)
    const { admin, node, project, service, application, p, version, license, products, licenses } = await seed(browser, url, runtime, page)
    const start = url + '/console/capabilities'
    const filter = field(page, '筛选有效权限')
    const dialog = page.getByRole('dialog', { name: '全局搜索' })
    const input = field(dialog, '查找资源和功能')
    const options = dialog.getByRole('listbox').getByRole('option')
    const reads = [], errors = []
    page.on('pageerror', error => errors.push(error.name))
    page.on('request', request => {
      const path = new URL(request.url()).pathname
      if (/^\/api\/v1\/(products|nodes|licenses)(?:\/|$)/.test(path)) reads.push(path)
    })
    await page.goto(start)
    const keyword = 'clients.read'
    await filter.waitFor()
    await filter.fill(keyword)
    await text(page, keyword).waitFor()
    async function lookup(kind, id) {
      await filter.press('Control+k')
      await input.waitFor()
      await field(dialog, '搜索类型').selectOption(kind)
      await input.fill(id)
      await options.filter({ hasText: id }).waitFor()
      assert.equal(await options.count(), 1)
      await noOverflow(page)
    }
    async function visit(kind, id, target, marker) {
      await lookup(kind, id)
      await input.press('Enter')
      await page.waitForURL(url + '/console/' + target)
      await marker.waitFor()
      await noOverflow(page)
      assert.ok(!page.url().includes(keyword))
      await page.goBack()
      await page.waitForURL(start)
      await filter.waitFor()
      assert.equal(await filter.inputValue(), keyword, kind + ' should restore the permission filter')
      assert.equal(await filter.evaluate(el => document.activeElement === el && el.tabIndex === 0), true, kind)
    }

    await filter.press('Meta+k')
    await input.waitFor()
    await input.fill(node.name)
    for (const [id, label] of [[node.id, '服务器'], [service.id, '服务'], [project.id, '项目']]) {
      await text(options.filter({ hasText: id }), label).waitFor()
    }
    assert.equal(await options.count(), 3)
    const index = (await options.locator('code').allTextContents()).indexOf(service.id)
    assert.ok(index >= 0, 'the service must expose its own identifier')
    for (let i = 0; i < index; i++) await input.press('ArrowDown')
    await dialog.getByRole('option', { selected: true }).filter({ hasText: service.id }).waitFor()
    await input.press('Enter')
    await page.waitForURL(url + '/console/services?service=' + service.id)
    await button(page, '复制服务编号').waitFor()
    await button(page, '返回我的权限').click()
    await filter.waitFor()
    assert.equal(await filter.inputValue(), keyword, 'return from the same-name service')

    await visit('server', node.id, 'catalog?resource=' + node.id, text(page, node.name))
    assert.deepEqual(reads, [])
    await visit('client', application.id, 'clients?app=' + application.id, text(page, '启用应用后再授予实例范围。'))
    await page.setViewportSize({ width: 390, height: 800 })
    const detail = 'products?product=' + p.id
    await visit('product', p.id, detail, button(page, '版本记录'))
    await visit('version', version.id, detail + '&version=' + version.id, text(page, '指定版本'))
    await page.setViewportSize({ width: 1440, height: 900 })
    const link = 'licenses?product=' + p.id + '&license=' + license
    await visit('license', license, link, text(page, '许可变更记录'))

    // Revoke while an option is selected. Discard the result, then issue a
    // new search and verify the license is useful without any product read.
    const revoke = ({ id, revision }) => api(admin, url, 'iam/bindings/revoke', { id, revision })
    await lookup('version', version.id)
    await revoke(products)
    await dialog.waitFor({ state: 'hidden' })
    await filter.waitFor()
    reads.length = 0
    await lookup('license', license)
    assert.ok(!(await dialog.innerText()).includes(p.name))
    await input.press('Enter')
    await text(page, '许可变更记录').waitFor()
    assert.deepEqual(reads, ['/api/v1/licenses/detail'])
    await revoke(licenses)
    await text(page, '没有访问权限').first().waitFor()
    reads.length = 0
    await page.goto(url + '/console/' + link)
    await text(page, '没有访问权限').first().waitFor()
    assert.deepEqual(reads, [])
    assert.deepEqual(errors, [])

    await api(admin, url, 'spaces', { slug: 'south', name: '南区' })
    await admin.goto(start)
    const mine = field(admin, '筛选有效权限')
    await mine.waitFor()
    await mine.fill('原空间专用筛选')
    await button(admin, '账号菜单').click()
    await admin.getByRole('menuitem', { name: '个人安全', exact: true }).click()
    await admin.waitForURL(url + '/console/security')
    await choose(admin, '切换空间', '南区 · south')
    await admin.waitForURL(url + '/console/home')
    await text(admin, '南区 · south').first().waitFor()
    // Return to the very history entry that held the previous space's filter.
    await admin.goBack()
    await admin.waitForURL(start)
    await mine.waitFor()
    assert.equal(await mine.inputValue(), '')
    assert.equal(await admin.evaluate(() => JSON.stringify(history.state).includes('原空间专用筛选')), false)
    await page.close()
    await admin.close()
    console.log('Search to catalog, client, product, version and license, keyboard return, revocation and space isolation passed')
  }, undefined, 'complete', { devices: true, monitorLoopback: true })
} finally { await browser.close() }
