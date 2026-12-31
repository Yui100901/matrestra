import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, field, member, noOverflow, text } from './live.mjs'
import { resourceTarget } from '../src/features/account/searchDestinations.ts'

const cases = {
  server: 'servers?server=x', node: 'nodes?node=x', group: 'node-groups?group=x', device: 'devices?node=p',
  project: 'projects?project=x', environment: 'projects?project=p&tab=environments&environment=x',
  service: 'services?service=x', resource: 'catalog?resource=x', repository: 'projects?project=p&repository=x&tab=delivery',
  build: 'projects?project=p&build=x&tab=delivery', artifact: 'projects?project=p&artifact=x&tab=delivery',
  container: 'containers?project=p&operation=x', graph: 'engine?graph=x', scene: 'scenes?project=p&scene=x',
  plan: 'ops?plan=x', client: 'clients?app=x', product: 'products?product=x',
  version: 'products?product=p&version=x', license: 'licenses?product=p&license=x',
}
for (const [kind, url] of Object.entries(cases)) {
  const hit = { kind, id: 'x', parentId: 'p' }
  // The unified workspace still requires the delivery module for its records.
  const id = url.endsWith('&tab=delivery') ? 'delivery' : url.split('?')[0]
  const installed = [{ id, href: '/console/' + id }]
  assert.equal(resourceTarget(hit, installed).href, '/console/' + url)
  assert.equal(resourceTarget(hit, []), undefined)
  if (id === 'delivery') assert.equal(resourceTarget(hit, [{ id: 'projects', href: '/console/projects' }]), undefined)
  if (url.includes('=p')) assert.equal(resourceTarget({ ...hit, parentId: '' }, installed), undefined)
}
assert.equal(resourceTarget({ kind: 'server', catalog: true, id: 'a&resource=b' },
  [{ id: 'catalog', href: '/console/catalog' }]).href, '/console/catalog?resource=a%26resource%3Db')
assert.equal(resourceTarget({ kind: 'constructor', id: 'x' }, []), undefined)

const imageLink = [{ id: 'images', href: '/console/images' }]
const digest = 'sha256:' + 'c'.repeat(64)
const local = { kind: 'image', id: digest, status: 'inventoried', parentId: 'proj', targetId: 'docker:1' }
const tag = { ...local, id: 'build_3', status: 'registry' }
assert.equal(resourceTarget(local, imageLink).href, '/console/images?project=proj&target=docker%3A1&image=' + encodeURIComponent(digest))
assert.equal(resourceTarget(tag, imageLink).href, '/console/images?project=proj&target=docker%3A1&view=registry&tag=build_3')
assert.equal(resourceTarget({ ...tag, targetId: '' }, imageLink).href, '/console/images?project=proj&view=project-registry&tag=build_3')
for (const bad of [{ ...local, targetId: '' }, { ...local, id: 'unknown' }, { ...tag, parentId: '' },
  { ...tag, id: 'x&operation=change' }, { ...tag, targetId: '/other' }, { ...tag, status: 'other' }]) {
  assert.equal(resourceTarget(bad, imageLink), undefined)
}
assert.equal(resourceTarget(local, []), undefined)

const browser = await launch()
try {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 1360, height: 850 } })
    page.setDefaultTimeout(12000)
    const issues = [], requests = []
    page.on('pageerror', error => issues.push(error.name))
    const match = '**/api/v1/resources/search'
    page.on('request', req => { if (req.url().endsWith('/resources/search')) requests.push(req.postDataJSON()) })
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'projects')
    const user = await member(admin, page, url)
    const access = await assign(admin, url, user.id, '项目维护', ['projects.create', 'projects.read', 'projects.manage'])
    await assign(admin, url, user.id, '节点维护', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read', 'nodes.manage', 'nodes.groups'])
    const post = (path, input) => api(page, url, path, input)
    const create = name => post('projects/apply', { change: { action: 'create', name } })
    const project = await create('南楼值班')
    const other = await create(project.name)
    await post('projects/apply', { change: {
      action: 'environment', projectId: project.id, revision: project.revision, name: '生产环境',
    } })
    const type = await post('nodes/types/publish', { definition: {
      name: '主机样例', kind: 'server', schema: { properties: [], actions: [], events: [] },
    } })
    const host = await post('nodes/save', { change: { action: 'create', name: project.name,
      typeId: type.id, version: 1, endpoints: [] } })
    for (let i = 0; i < 12; i++) await create('列表样本' + String(i).padStart(2, '0'))
    const address = url + '/console/projects'
    const trigger = button(page, '全局搜索')
    const dialog = page.getByRole('dialog', { name: '全局搜索' })
    const query = field(dialog, '查找资源和功能')
    const results = dialog.getByRole('listbox').getByRole('option')
    const option = id => results.filter({ hasText: id })
    const kind = field(dialog, '搜索类型')
    const open = async (key = '') => {
      if (key) await page.keyboard.press(key)
      else await trigger.click()
      await query.waitFor()
      await page.waitForFunction(() => document.activeElement?.getAttribute('aria-label') === '查找资源和功能')
    }
    await page.goto(address)
    await text(page, '可见项目 14 个').waitFor()
    await open()
    await query.dispatchEvent('compositionstart')
    await query.fill('nanlou')
    await page.waitForTimeout(330)
    assert.deepEqual(requests, [])
    await query.fill(project.name)
    await query.dispatchEvent('compositionend')
    await option(host.id).waitFor()
    assert.deepEqual(requests.map(r => r.keyword), [project.name])
    assert.equal(await results.count(), 4)
    await option(other.id).waitFor()
    await kind.selectOption('project')
    await option(project.id).waitFor()
    assert.equal(await results.count(), 2)
    await query.press('ArrowDown')
    const active = dialog.locator('[role=option][aria-selected=true]')
    const destination = await active.locator('code').innerText()
    assert.ok([other.id, project.id].includes(destination))
    await query.press('Enter')
    await button(page, '新增环境').waitFor()
    assert.equal(new URL(page.url()).searchParams.get('project'), destination)
    await page.goBack()
    await text(page, '可见项目 14 个').waitFor()

    await page.setViewportSize({ width: 320, height: 640 })
    const keywords = field(page, '搜索项目')
    await keywords.fill('列表样本')
    await keywords.press('Enter')
    await text(page, '可见项目 12 个').waitFor()
    const saved = await page.evaluate(() => { scrollTo(0, 300); return scrollY })
    assert.ok(saved > 0)
    await open('Control+k')
    await query.fill('列表样本')
    await button(dialog, '下一页').click()
    await button(dialog, '上一页').waitFor()
    assert.equal(requests.at(-1).offset, 10)
    assert.equal(await results.count(), 2)
    await noOverflow(page)
    // Reproduce scroll anchoring when cards finish laying out behind the
    // dialog, independent of browser font metrics and network timing.
    const shifted = await page.evaluate(y => { scrollTo(0, y + 16); return scrollY }, saved)
    assert.ok(shifted > saved)
    const id = await results.first().locator('code').innerText()
    await query.press('Enter')
    await button(page, '新增环境').waitFor()
    assert.equal(new URL(page.url()).searchParams.get('project'), id)
    await page.goBack()
    await text(page, '可见项目 12 个').waitFor()
    assert.equal(await keywords.inputValue(), '列表样本')
    await page.waitForFunction(y => Math.abs(scrollY - y) < 3, saved)

    await open('Meta+k')
    await query.fill('南楼 生产')
    await results.filter({ hasText: '生产环境' }).click()
    await button(page, '新增环境').waitFor()
    const params = new URL(page.url()).searchParams
    assert.equal(params.get('project'), project.id)
    assert.ok(params.get('environment'))
    assert.equal(params.get('tab'), 'environments')

    await page.setViewportSize({ width: 568, height: 320 })
    await open()
    await query.fill('不存在的名字')
    await text(dialog, '没有匹配结果，请调整关键词或类型。').waitFor()
    await query.press('Escape')
    await dialog.waitFor({ state: 'hidden' })
    await page.waitForFunction(() => document.activeElement?.getAttribute('aria-label') === '全局搜索')
    await open()
    await kind.selectOption('menu')
    const count = requests.length
    await query.fill('个人安全')
    await text(dialog, '个人安全').waitFor()
    await noOverflow(page)
    await query.press('Enter')
    await page.waitForURL(url + '/console/security')
    assert.equal(requests.length, count)

    await page.setViewportSize({ width: 1360, height: 780 })
    await open()
    let resume, started
    const release = new Promise(resolve => { resume = resolve })
    const intercepted = new Promise(resolve => { started = resolve })
    await page.route(match, async route => {
      started()
      await release
      await route.fulfill({ json: { total: 1, partial: false, items: [{ kind: 'project', name: '过时结果', id: 'stale' }] } })
    }, { times: 1 })
    const aborted = page.waitForEvent('requestfailed', { predicate: req => req.url().endsWith('/resources/search') })
    await query.fill('过时')
    await intercepted
    await query.fill(host.id)
    await option(host.id).waitFor()
    resume()
    await aborted
    assert.equal(await text(dialog, '过时结果').count(), 0)
    await page.route(match, async route => {
      const response = await route.fetch()
      await route.fulfill({ response, json: { ...await response.json(), partial: true } })
    }, { times: 1 })
    await query.fill(other.id)
    await button(dialog, '重试').waitFor()
    await option(other.id).waitFor()
    await button(dialog, '重试').click()
    await text(dialog, '资源 1 项').waitFor()
    await page.route(match, route => route.fulfill({ status: 503, json: { code: 'unavailable' } }), { times: 1 })
    await query.fill(project.name)
    await button(dialog, '重试').waitFor()
    assert.equal(await results.count(), 0)
    await query.press('Escape')
    await dialog.waitFor({ state: 'hidden' })

    await page.goto(address)
    await button(page,'新建项目').click()
    const draft = field(page, '项目名称')
    await draft.fill('草稿不会丢失')
    await open('Control+k')
    await query.fill(host.id)
    await option(host.id).click()
    const guard = page.getByRole('dialog', { name: '离开前处理未保存的修改' })
    await button(guard, '继续编辑').click()
    await guard.waitFor({ state: 'hidden' })
    assert.equal(await draft.inputValue(), '草稿不会丢失')
    assert.equal(await draft.evaluate(el => document.activeElement === el), true)
    await open('Control+k')
    await query.fill(host.id)
    await option(host.id).click()
    await button(guard, '放弃并离开').click()
    await page.waitForURL(url + '/console/servers?server=' + host.id)

    // Resolve the actual group, not just a hyperlink to the group list.
    const deviceType = await post('nodes/types/publish', { definition: {
      name: '照明', kind: 'device', schema: { properties: [], actions: [], events: [] },
    } })
    const memberNode = await post('nodes/save', { change: { action:'create', name:'庭院灯',
      typeId:deviceType.id, version:1, endpoints:[] } })
    const groups = []
    for (const name of ['值守轮次一', '值守轮次二']) {
      const group = { name, members: [{ id: memberNode.id, revision: memberNode.revision, sceneRole:'灯' }] }
      const { token } = await post('nodes/groups/review', { group })
      groups.push(await post('nodes/groups/save', { group, token }))
    }
    await page.setViewportSize({ width: 320, height: 740 })
    await open()
    await query.fill('值守轮次')
    await option(groups[0].id).waitFor()
    await option(groups[1].id).click()
    const linked = url + '/console/node-groups?group=' + groups[1].id
    await page.waitForURL(linked)
    await button(page, '编辑分组').waitFor()
    await text(page, groups[1].name).waitFor()
    assert.equal(await text(page, groups[0].name).count(), 0)
    await noOverflow(page)
    await page.reload()
    await button(page, '编辑分组').waitFor()
    await text(page, groups[1].name).waitFor()
    await button(page, '编辑分组').press('Enter')
    await field(page, '组名').fill('未保存的名称')
    await button(page, '取消').click()
    await page.waitForURL(linked)
    await text(page, groups[1].name).waitFor()
    await button(page, '编辑分组').press('Enter')
    await field(page, '组名').fill('值守轮次二改名')
    await button(page, '保存组名').press('Enter')
    await page.waitForURL(linked)
    await text(page, '值守轮次二改名').waitFor()
    await noOverflow(page)
    await page.goto(linked + '&group=' + groups[0].id)
    await text(page, '原分组不可用或无查看权限').waitFor()
    assert.equal(await button(page, '编辑分组').count(), 0)
    await page.setViewportSize({ width: 1360, height: 780 })

    // Test the actual names and legal destinations of this account's menu.
    // Menu-only searches do not depend on the order of similarly named objects.
    await page.goto(url + '/console/home')
    const nav = page.getByRole('navigation', { name: '功能导航' })
    await nav.getByRole('link', { name: '节点管理', exact: true }).waitFor()
    const rows = await nav.getByRole('link').evaluateAll(links => links.map(a => ({ name: a.getAttribute('aria-label'), href: a.href })))
    for (const [index, row] of rows.entries()) {
      assert.ok(row.name)
      await open('Control+k')
      await kind.selectOption('menu')
      await query.fill(row.name)
      await text(results.first(), row.name).waitFor()
      if (index % 2) await results.first().click()
      else {
        await query.press('ArrowDown')
        await query.press('ArrowUp')
        await query.press('Enter')
      }
      await dialog.waitFor({ state: 'hidden' })
      await page.waitForURL(row.href)
    }
    await open()
    await kind.selectOption('menu')
    await query.fill('节点清单')
    await text(results.first(), '节点清单').waitFor()
    await text(results.first(), '节点管理').waitFor()
    await query.press('Enter')
    await page.waitForURL(url + '/console/nodes')
    await open()
    await query.fill(project.name)
    await option(other.id).waitFor()
    await api(admin, url, 'iam/bindings/revoke', { id: access.id, revision: access.revision })
    await dialog.waitFor({ state: 'hidden' })
    await open()
    assert.equal(await query.inputValue(), '')
    await query.fill(project.name)
    await option(host.id).waitFor()
    assert.equal(await results.count(), 1)
    assert.equal(await option(other.id).count(), 0)
    await page.close()
    await admin.close()
    assert.deepEqual(issues, [])
    console.log('Global search routes, typing, paging, direct selection, history, draft and revocation passed')
  }, run => run('setup-code'), 'complete')
} finally { await browser.close() }
