import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, button, field, member, text } from './live.mjs'
import { fixtures, optional, paths, root } from './navigation-cases.mjs'
import { checkAccountMenu, pages } from './menu-layout.mjs'

const nav = page => page.getByRole('navigation', { name: '功能导航' })
const search = page => field(nav(page), '查找菜单')
const link = (page, name) => nav(page).getByRole('link', { name, exact: true })
const title = (page, name) => page.getByRole('heading', { level: 1, name, exact: true }).waitFor()
const denied = page => text(page.locator('main'), '没有访问权限').waitFor()
const base = p => p.permissions.every(point => /^(iam|platform)\./.test(point))

async function status(page, url, p, expected) {
  // Spaces are listed by /me. A duplicate of the fixture's existing slug
  // exercises the write gate without changing a space (409 versus 403).
  if (expected === 200 && p.id === 'spaces') expected = 409
  const target = url + '/api/v1/' + p.endpoint
  const response = p.body ? await page.request.post(target, { data: p.body }) : await page.request.get(target)
  assert.equal(response.status(), expected, p.id + ' ' + p.endpoint)
}

async function find(page, item, allowed) {
  const name = item.id === 'references' ? '我的凭据引用' : item.id === 'notifications' ? '我的邮箱' : item.label
  for (const query of new Set([item.label, name])) {
    await search(page).fill(query)
    const email = query === '我的邮箱'
    const a = link(page, email ? query : item.label)
    if (allowed) {
      const current = new URL(page.url())
      const node = current.pathname === item.path && current.searchParams.get('node')
      assert.equal(await a.getAttribute('href'), email ? item.path + '?view=email' : node ? item.path + '?node=' + node : item.path)
    } else assert.equal(await a.count(), 0, item.id)
    await search(page).press('Escape')
  }
  if (!item.personal) return
  await button(page, '账号菜单').click()
  const option = page.getByRole('menuitem', { name, exact: true })
  await page.getByRole('menuitem', { name: '个人安全', exact: true }).waitFor()
  assert.equal(await option.count(), Number(allowed), item.id)
  await page.keyboard.press('Escape')
  await page.getByRole('menu').waitFor({ state: 'hidden' })
}

// An inaccessible direct URL may bootstrap the session. It must not
// mount a page and attempt to read the old business data in the background.
async function unavailable(page, url, item) {
  const reads = []
  function observe(req) {
    const path = new URL(req.url()).pathname
    if (path.startsWith('/api/v1/') && !['/api/v1/setup', '/api/v1/me', '/api/v1/me/events'].includes(path)) reads.push(path)
  }
  page.on('request', observe)
  try {
    await page.goto(url + item.bookmark)
    await denied(page)
    assert.equal(await page.title(), '无访问权限 · Matrestra')
    await find(page, item, false)
    assert.deepEqual(reads, [], item.id + ' leaked a request')
  } finally {
    page.off('request', observe)
  }
}

async function core(admin, url, runtime) {
  await root(admin, url, runtime)
  // This binary has no optional IDs. Reuse a well-formed ID for the
  // absence tests. No object routes or optional chunks should be touched.
  const ref = (await api(admin, url, 'me')).member
  return paths({ node: ref, server: ref, endpoint: ref, snapshot: ref, graph: ref, service: ref,
    project: ref, product: ref, actor: ref, grant: ref })
}

async function deactivate(admin, url, runtime) {
  const data = await fixtures(admin, url, runtime)
  const all = paths(data)
  const mail = all.find(p => p.id === 'notifications')
  const inbox = all.find(p => p.id === 'inbox')
  const active = {
    ops: 'ops', notifications: 'notifications', logs: 'logs', services: 'services', licenses: 'licenses',
    products: 'products', events: 'inbox', telemetry: 'telemetry', containers: 'containers',
    engine: 'calendar', clients: 'clients', scenes: 'scenes', projects: 'settings', batches: 'batches',
    ai: 'ai', vault: 'references', actions: 'actions', identity: 'device-overview', nodes: 'tasks', catalog: 'catalog',
  }
  const live = await admin.context().newPage()
  live.setDefaultTimeout(12000)
  for (const id of optional.toReversed()) {
    if (id === 'notices') {
      await live.goto(url + inbox.path)
      await button(live, '刷新通知').waitFor()
      await button(live, '刷新订阅').waitFor()
    }
    if (id === 'delivery') {
      await live.goto(url + '/console/projects?project=' + data.project.id + '&tab=delivery&panel=repos')
      await live.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name: '仓库', exact: true }).waitFor()
    }
    const current = all.find(p => p.id === active[id])
    if (current) {
      await live.goto(url + current.path)
      await title(live, current.label)
    }
    const { token } = await api(admin, url, 'modules/' + id + '/preview', { enable: false })
    assert.ok(token, 'cannot disable ' + id)
    await api(admin, url, 'modules/apply', { token })
    if (id === 'delivery') {
      await live.getByText('此项目分区不可用或未授权，请重新选择。').waitFor()
      assert.equal(await live.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name: '仓库', exact: true }).count(), 0)
      await api(live, url, 'delivery/overview', { projectId: data.project.id }, 403)
    }
    if (current) {
      await denied(live)
      await find(live, current, false)
      delete active[id]
      console.log('pass live', id, current.id)
    }
    if (id === 'notices') {
      // A shared page stays open until its last source disappears.
      await button(live, '刷新通知').waitFor({ state: 'hidden' })
      await title(live, inbox.label)
      await find(live, inbox, true)
      await status(live, url, inbox, 403)
      const read = live.waitForResponse(url + '/api/v1/events/feed')
      await button(live, '刷新订阅').click()
      assert.equal((await read).status(), 200)
    }
    if (id === 'actions') {
      // The final execution source is gone, but a pending group freeze
      // still has a reviewer. The tasks page closes only with nodes.
      const read = live.waitForResponse(url + '/api/v1/nodes/groups/reviews')
      await link(live, '任务中心').press('Enter')
      await title(live, '任务中心')
      assert.equal((await read).status(), 200)
      await api(live, url, 'actions/tasks', {}, 403)
    }
    if (id === 'notifications') {
      await unavailable(admin, url, mail)
      await status(admin, url, mail, 404)
      await admin.goto(url + inbox.path)
      await title(admin, inbox.label)
      await find(admin, inbox, true)
      await status(admin, url, inbox, 200)
      await admin.goto('about:blank')
    }
  }
  assert.deepEqual(Object.keys(active), [], 'unverified module transitions')
  await live.close()
  return all
}

async function inactive(browser, tag) {
  await withHost(tag ? 'dist-complete' : 'dist', async (url, _, runtime) => {
    const context = await browser.newContext()
    const admin = await context.newPage()
    admin.setDefaultTimeout(12000)
    const all = tag ? await deactivate(admin, url, runtime) : await core(admin, url, runtime)
    for (const p of all) {
      if (base(p)) {
        await admin.goto(url + p.path)
        await title(admin, p.label)
        await find(admin, p, true)
        await status(admin, url, p, 200)
      } else {
        await unavailable(admin, url, p)
        await status(admin, url, p, tag && p.id !== 'notifications' ? 403 : 404)
      }
      console.log('pass', tag ? 'inactive' : 'core', p.id)
    }
    const headings = await nav(admin).getByRole('button').evaluateAll(list => list.map(b => b.textContent).filter(Boolean))
    assert.deepEqual(headings, ['空间管理'])
    await admin.goto(url + '/console/authorize')
    if (tag) {
      // A compiled but disabled consent endpoint cannot offer a decision.
      await title(admin, '确认应用授权')
      await admin.getByRole('link', { name: '返回个人安全' }).waitFor()
      assert.equal(await button(admin, '同意并返回应用').count(), 0)
      assert.equal(await nav(admin).count(), 0)
    } else await denied(admin)
    await context.close()
  }, undefined, tag, { devices: !!tag, monitorLoopback: !!tag })
}

async function revoke(admin, url, binding) {
  await api(admin, url, 'iam/bindings/revoke', { id: binding.id, revision: binding.revision })
}

// Adjacent tools share a row, not grants. Exercise partial changes while the
// page is live, as well as URLs copied before a particular grant disappeared.
async function partial(page, admin, url, user, data, all) {
  const entry = id => all.find(p => p.id === id)
  const give = (name, permissions, scope) => assign(admin, url, user.id, name, permissions, scope)
  const remove = grant => revoke(admin, url, grant)
  const visit = async id => {
    const p = entry(id)
    await page.goto(url + p.bookmark)
    await title(page, p.label)
    await find(page, p, true)
  }

  const members = await give('仅成员', ['iam.members'])
  await page.evaluate(() => sessionStorage.setItem('matrestra.menu.v1', '[]'))
  await visit('members')
  await search(page).fill('空间与权限')
  assert.deepEqual(await nav(page).getByRole('link').allTextContents(), ['成员管理'])
  await search(page).fill('空间管理')
  await text(nav(page), '没有匹配的功能').waitFor()
  await search(page).press('Enter')
  assert.equal(new URL(page.url()).pathname, '/console/members')
  await search(page).press('Escape')
  assert.deepEqual(await nav(page).getByRole('link').allTextContents(), ['工作台', '成员与空间'])
  assert.equal(await pages(page, '成员与空间').count(), 0)
  assert.equal(await link(page, '成员与空间').getAttribute('href'), '/console/members')
  await checkAccountMenu(page, ['个人安全', '我的权限'])
  await find(page, entry('spaces'), false)
  await status(page, url, entry('spaces'), 403)
  await unavailable(page, url, entry('spaces'))

  // Losing the second page removes the in-page navigation, but not
  // the stable domain entry or the still-authorized member list.
  const spaces = await give('管理空间', ['platform.spaces'])
  await visit('members')
  const section = pages(page, '成员与空间')
  await section.getByRole('link', { name: '空间管理', exact: true }).waitFor()
  await remove(spaces)
  await section.waitFor({ state: 'detached' })
  await title(page, '成员管理')
  assert.equal(await link(page, '成员与空间').getAttribute('aria-current'), 'page')
  await find(page, entry('spaces'), false)
  await status(page, url, entry('spaces'), 403)
  await remove(members)
  await denied(page)

  const container = entry('containers')
  const scope = { project: data.project.id, environment: 'workspace', node: 'workspace', object: data.project.id }
  const view = await give('无产物读取权', ['projects.read', 'delivery.read', 'containers.read'], scope)
  const artifacts = await give('交付产物', ['delivery.read', 'delivery.artifacts'], scope)
  // The row is usable, but a copied URL from a different project must not
  // start its inventory query or silently substitute the accessible project.
  const loads = []
  const recordInventory = req => { if (req.url() === url + '/api/v1/containers') loads.push(req.method()) }
  page.on('request', recordInventory)
  await page.goto(url + container.path + '?project=' + data.otherProject.id)
  await text(page, '当前项目不可用或链接不明确，请重新选择项目。').waitFor()
  assert.equal(await page.locator('main').getByText(data.otherProject.name).count(), 0)
  assert.equal(await button(page, '复制项目编号').count(), 0)
  assert.deepEqual(loads, [])
  page.off('request', recordInventory)
  await api(page, url, 'containers', { projectId: data.otherProject.id }, 403)
  await visit('containers')
  await text(page, data.project.name).first().waitFor()
  await status(page, url, container, 200)
  await remove(artifacts)
  await denied(page)
  await find(page, container, false)
  await status(page, url, container, 403)
  await unavailable(page, url, container)
  await page.goto(url + '/console/projects?project=' + data.project.id + '&tab=delivery&panel=repos')
  await page.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name: '仓库', exact: true }).waitFor()
  await remove(view)
  // Let the live revocation unmount the delivery view and its debounced
  // project search before recording the next direct visit.
  await denied(page)

  const host = await give('仅主机', ['ssh.read'])
  await unavailable(page, url, entry('servers'))
  await status(page, url, entry('servers'), 403)
  await remove(host)
  const node = await give('单节点', ['nodes.read'], data.scope)
  await visit('nodes')
  assert.deepEqual((await api(page, url, 'nodes')).map(n => n.id), [data.node.id])
  await api(page, url, 'nodes/detail', { id: data.server.id }, 403)
  await remove(node)
  await denied(page)

  const reads = new Set()
  const record = req => reads.add(new URL(req.url()).pathname)
  page.on('request', record)
  const group = await give('无节点读取权', ['nodes.groups'])
  await visit('node-groups')
  assert.equal(await link(page, '节点管理').getAttribute('href'), '/console/node-groups')
  assert.equal(await pages(page, '节点管理').count(), 0)
  await page.getByText(/查看分组需要组内全部节点的读取权限/).waitFor()
  assert.ok(!reads.has('/api/v1/nodes/groups') && !reads.has('/api/v1/nodes'))
  await remove(group)
  await denied(page)

  const events = await give('仅事件', ['events.read'])
  await visit('inbox')
  await page.getByText(/查看订阅告警需要/).waitFor()
  assert.ok(!reads.has('/api/v1/notices/list') && !reads.has('/api/v1/events/feed'))
  await remove(events)
  await denied(page)
  const feed = await give('可读订阅', ['events.read', 'events.subscribe', 'telemetry.read'])
  const response = page.waitForResponse(url + '/api/v1/events/feed')
  await visit('inbox')
  assert.equal((await response).status(), 200)
  assert.ok(!reads.has('/api/v1/notices/list'))
  const identity = await give('接入', ['identity.read'])
  await visit('devices')
  await remove(identity)
  await denied(page)
  await find(page, entry('devices'), false)
  await find(page, entry('telemetry'), true)
  await status(page, url, entry('devices'), 403)
  await status(page, url, entry('device-overview'), 200)
  await visit('device-overview')
  assert.equal(await pages(page, '设备管理').getByRole('link', { name: '设备接入' }).count(), 0)
  await remove(feed)
  await denied(page)
  page.off('request', record)
  console.log('Shared rows, partial revocation, object scope and separate event access passed')
}

async function isolated(browser) {
  await withHost('dist-complete', async (url, _, runtime) => {
    const admin = await browser.newPage()
    const data = await fixtures(admin, url, runtime)
    const all = paths(data)
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    page.setDefaultTimeout(12000)
    const user = await member(admin, page, url, 'specialist', '专项成员', 'default')
    // A grant cannot silently gain role management or omit prerequisites.
    for (const permission of ['iam.bindings', 'iam.delegation']) {
      await api(admin, url, 'iam/roles', { name: '缺少依赖', permissions: [permission] }, 400)
    }
    const problems = []
    page.on('pageerror', err => problems.push(err.name))
    page.on('response', res => {
      const path = new URL(res.url()).pathname
      if (path.startsWith('/api/v1/') && res.status() >= 400) problems.push(path + ' ' + res.status())
    })
    for (const p of all.filter(p => p.permissions.length)) {
      const grant = await assign(admin, url, user.id, '专项 ' + p.id, p.permissions)
      const me = await api(page, url, 'me')
      assert.deepEqual([...me.permissions, ...me.scoped].sort(), p.permissions.toSorted())
      await page.goto(url + p.path)
      await title(page, p.label)
      await find(page, p, true)
      await status(page, url, p, 200)
      if (p.id === 'grant-groups' || p.id === 'delegation') {
        await status(page, url, all.find(item => item.id === 'members'), 403)
        await find(page, all.find(item => item.id === 'effective'), false)
      }
      assert.deepEqual(problems, [], p.id + ' unexpected requests')
      // No reload or re-login between revocation and loss of the live view.
      await revoke(admin, url, grant)
      await denied(page)
      await find(page, p, false)
      assert.deepEqual(await nav(page).getByRole('link').allTextContents(), ['工作台'])
      assert.equal(await nav(page).locator('button[aria-expanded]').count(), 0)
      await status(page, url, p, 403)
      await unavailable(page, url, p)
      problems.length = 0
      console.log('pass revoke', p.id)
    }
    await partial(page, admin, url, user, data, all)
    const personal = all.filter(p => !p.permissions.length)
    for (const p of personal) {
      await page.goto(url + p.path)
      await title(page, p.label)
      await find(page, p, true)
      await status(page, url, p, 200)
    }
    await api(page, url, 'logout', {})
    for (const p of personal) {
      await page.goto(url + p.path)
      await title(page, '登录')
      assert.equal(await nav(page).count(), 0)
      await status(page, url, p, 401)
      console.log('pass logout', p.id)
    }
    await page.close()
    await admin.close()
  }, undefined, 'complete', { devices: true, monitorLoopback: true })
}

const browser = await launch()
try {
  if (process.argv[2] !== 'installation') await isolated(browser)
  if (process.argv[2] !== 'permissions') {
    await inactive(browser, '')
    await inactive(browser, 'complete')
  }
} finally { await browser.close() }
