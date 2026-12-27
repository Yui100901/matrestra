import assert from 'node:assert/strict'
import { existsSync, readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { namedGrants, verifyLamp } from './authorization-scopes.mjs'
import { launch, withHost } from './runtime.mjs'
import { recheckInView, visibleRecheck } from './module-recheck.mjs'
import { api, assign, button, choose, enable, field, identifier, member, newProjectFrom, noOverflow, secret, settledDialog, text, verifyCopy } from './live.mjs'

const hostChecks = {
  repos: ['项目仓库', 'git_sources', '可信 Git 来源'],
  builds: ['构建配置', 'build_hosts', '构建主机'],
  deploy: ['跨机部署', 'deploy_hosts', '部署主机'],
}
async function inspectHost(page, url, project, panel, reorder = false) {
  const [tab, check, label] = hostChecks[panel]
  const link = page.getByRole('link', { name: '查看模块自检', exact: true })
  const address = '/console/modules?module=delivery&check=' + check
  assert.equal(await link.getAttribute('href'), address)
  await link.press('Enter')
  await page.waitForURL(url + address)
  const row = page.getByRole('group', { name: label, exact: true })
  const focused = row.and(page.locator('[aria-current=true]:focus'))
  await focused.waitFor()
  const top = await visibleRecheck(page, row)
  console.log('Host recheck', check, page.viewportSize().width + 'px viewport, top', top + 'px')
  await text(row, 'MATRESTRA_' + check.toUpperCase()).waitFor()
  await text(row, '0 项').waitFor()
  const setup = row.getByRole('link', { name: panel === 'repos' ? '配置 Git 仓库' : '设置' + label, exact: true })
  const destination = new URL(await setup.getAttribute('href'), url)
  assert.equal(destination.pathname, '/console/projects')
  assert.equal(destination.searchParams.get('tab'), 'delivery')
  assert.equal(destination.searchParams.get('panel'), panel === 'repos' ? 'repos' : 'hosts')
  assert.equal(await row.getByText(/重启服务/).count(), 0)
  assert.equal(await field(page, '查找模块').inputValue(), 'delivery')
  await noOverflow(page)
  if (reorder) {
    // A different project may now sort before the first implicit selection.
    await api(page, url, 'projects/apply', { change: { action: 'create', name: 'A 新项目' } })
  }
  const restored = async () => {
    if (panel === 'builds') await page.getByRole('navigation', { name: '项目分区' })
      .getByRole('link', { name: '构建', exact: true }).and(page.locator('[aria-current=page]')).waitFor()
    else await page.getByRole('tab', { name: tab, exact: true, selected: true }).waitFor()
    await identifier(page, project.id).first().waitFor()
    const params = new URL(page.url()).searchParams
    assert.equal(params.get('project'), project.id)
    assert.equal(params.get('panel'), panel)
    await link.waitFor()
  }
  async function focusReturn() {
    await page.keyboard.press('Tab')
    assert.ok(await setup.evaluate(el => el === document.activeElement))
    await page.keyboard.press('Tab')
    assert.ok(await button(row, '返回来源页').evaluate(el => el === document.activeElement))
  }
  await focusReturn()
  await page.keyboard.press('Tab')
  assert.ok(await button(row, '重新检查').evaluate(el => el === document.activeElement))
  await recheckInView(page, row)
  if (panel === 'repos') {
    await verifyCopy(page, '复制处理清单', [
      '交付配置 · 可信 Git 来源',
      '当前空间 · 0 项。未登记可信仓库来源。',
      '进入项目管理 → 选择项目 → 仓库，添加 Git 仓库并保存。',
      '保存后直接生效。请回到交付页面核对项目和使用权限。',
    ].join('\n'), row)
    await page.keyboard.press('Shift+Tab')
    assert.ok(await button(row, '重新检查').evaluate(el => el === document.activeElement))
  }
  await page.keyboard.press('Shift+Tab')
  assert.ok(await button(row, '返回来源页').evaluate(el => el === document.activeElement))
  await page.keyboard.press('Enter')
  await restored()
  if (reorder) {
    // On Forward the precise check must win over the saved module card,
    // even when the list is not available at navigation time.
    const modules = '**/api/v1/modules'
    const gate = Promise.withResolvers()
    await page.route(modules, async route => { await gate.promise; await route.continue() }, { times: 1 })
    try {
      const requested = page.waitForRequest(modules)
      await page.goForward()
      await requested
      await field(page, '查找模块').waitFor()
      assert.equal(await row.count(), 0)
    } finally {
      gate.resolve()
    }
    await focused.waitFor()
    await focusReturn()
    await button(page, '返回项目管理').click()
    await restored()
    // The host can lose a check after a restart into a different assembly.
    // Drop the old details but keep a keyboard path back to this exact tab.
    await link.press('Enter')
    await focused.waitFor()
    await page.route(modules, route => route.fulfill({ json: [] }), { times: 1 })
    await button(row, '重新检查').press('Enter')
    await text(page, '当前安装包未提供该自检项，请联系部署管理员核对。').waitFor()
    assert.equal(await row.count(), 0)
    assert.equal(await button(page, '复制处理清单').count(), 0)
    await noOverflow(page)
    await page.keyboard.press('Tab')
    assert.ok(await button(page, '返回来源页').evaluate(el => el === document.activeElement))
    await page.keyboard.press('Enter')
    await restored()
  }
}

async function requestChecks(admin, viewer, url, visitor, project) {
  await assign(admin, url, visitor.id, '查看交付缺项', ['projects.read', 'delivery.read', 'delivery.artifacts'])
  await viewer.setViewportSize({ width: 320, height: 840 })
  let requests = 0
  viewer.on('request', req => { if (new URL(req.url()).pathname === '/api/v1/modules') requests++ })
  for (const [panel, [, , label]] of Object.entries(hostChecks)) {
    await viewer.goto(url + '/console/delivery?project=' + project.id + '&panel=' + panel)
    await viewer.getByText('请向平台管理员申请核对' + label).waitFor()
    assert.equal(await viewer.getByRole('link', { name: '查看模块自检' }).count(), 0)
    assert.equal(await viewer.getByRole('button', { name: /添加 Git 仓库$/ }).count(), 0)
    assert.equal(await viewer.getByText(/MATRESTRA_/).count(), 0)
    await noOverflow(viewer)
  }
  assert.equal(requests, 0)
}

// An installation with two lights has nodes, but no hosts or ready-to-use
// project resources. Follow the same-page links as well as direct URLs.
async function deliveryPrerequisites(page, url) {
  await enable(page, url, 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers', 'services', 'logs', 'ops')
  const project = await newProjectFrom(page, url, 'delivery', '项目交付', '交付引导')
  const open = panel => page.goto(url + '/console/delivery?project=' + project.id + '&panel=' + panel)
  const link = name => page.getByRole('link', { name, exact: true })
  const check = async (hint, action) => {
    await page.getByText(hint).waitFor()
    if (action) await link(action).waitFor()
    await noOverflow(page)
  }
  await page.setViewportSize({ width: 320, height: 840 })
  await page.goto(url + '/console/delivery')
  await button(page, project.name).click()
  await page.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name: '仓库', exact: true }).click()
  await check(/^暂无可用的代码来源/, '查看模块自检')
  assert.equal(new URL(page.url()).pathname, '/console/projects')
  await inspectHost(page, url, project, 'repos', true)
  for (const width of [390, 1440]) {
    await page.setViewportSize({ width, height: width === 1440 ? 900 : 844 })
    await inspectHost(page, url, project, 'repos')
  }
  await page.setViewportSize({ width: 320, height: 840 })
  await open('artifacts')
  await check(/^产物由构建任务自动登记/, '前往构建配置')
  await link('前往构建配置').click()
  await check(/核验 SSH 后启用构建用途/, '接入项目服务器')
  await inspectHost(page, url, project, 'builds')
  assert.equal(await button(page, '新建构建配置').count(), 0)
  assert.equal(new URL(page.url()).searchParams.get('project'), project.id)
  await open('wizard')
  await button(page, '生成交付草稿').click()
  await check(/^可先保存草稿/, '前往构建配置')
  await button(page, '取消向导').click()
  await open('releases')
  await check(/^先准备已核验的产物和生产部署目标/, '前往跨机部署')
  await link('前往跨机部署').click()
  await check(/核验 SSH 后启用部署用途/, '接入项目服务器')
  await inspectHost(page, url, project, 'deploy')
  await page.setViewportSize({ width: 390, height: 844 })
  assert.equal(await button(page, '新建部署目标').count(), 0)
  await open('migrations')
  await check(/^先登记 Jenkins 作业及依赖/)
  await open('hooks')
  await check(/^新建绑定需要先在「项目仓库」登记/, '前往项目仓库')
  await link('前往项目仓库').click()
  await check(/^暂无可用的代码来源/)
  await page.goto(url + '/console/containers?project=' + project.id)
  await check(/^当前项目没有可用的容器主机/, '查看部署目标')
  await link('查看部署目标').click()
  await check(/核验 SSH 后启用部署用途/)
  await page.goto(url + '/console/ops')
  await check(/^请登记服务器（server）类型节点/, '核对 SSH 接入')
  assert.equal(await button(page, '新建方案').count(), 0)
  await link('核对 SSH 接入').click()
  await check(/^当前没有可见服务器/, '登记服务器')
  console.log('Root with lights only, all eight delivery panels, container and ops prerequisites passed')
  return project
}

// Registration stores metadata only. No Git fetch, SSH connection or external
// service is required to run the ordinary project chain.
async function projectDelivery(page, url, project) {
  const section = name => page.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name, exact: true }).click()
  const click = name => button(page, name).click()
  await page.goto(url + '/console/projects?project=' + project.id)
  await section('仓库')
  await page.getByRole('button', { name: /添加 Git 仓库$/ }).click()
  await field(page, 'Git 仓库地址').fill('https://git.example.test/team/frontend.git')
  await click('保存并选用')
  assert.equal(await field(page, '仓库1别名').inputValue(), 'frontend')
  await click('保存仓库')
  await button(page, '锁定提交').waitFor()
  const sources = await api(page, url, 'delivery/repositories', { id: project.id })
  assert.equal(sources.set.items[0].origin, 'frontend')
  assert.equal(sources.locks.length, 0)
  const modules = await api(page, url, 'modules')
  assert.equal(modules.find(m => m.id === 'delivery').checks.find(c => c.code === 'git_sources').count, 1)

  await section('项目服务')
  await page.getByRole('button', { name: /登记服务$/ }).click()
  await field(page, '服务名称').fill('控制台前端')
  await field(page, '服务标识').fill('frontend')
  await click('保存服务')
  await text(page, '控制台前端').waitFor()
  assert.equal((await api(page, url, 'delivery/targets', { id: project.id })).targets.length, 0)

  await section('执行链')
  await page.getByRole('button', { name: /新建执行链$/ }).click()
  await field(page, '执行链名称').fill('项目试跑')
  await click('创建并编辑执行链')
  await click('发布预检')
  await click('确认发布')
  await click('手动启动')
  const [response] = await Promise.all([page.waitForResponse('**/api/v1/engine/start'), click('确认启动')])
  assert.equal(response.status(), 200)
  const { id, graphId } = await response.json()
  const graph = await api(page, url, 'engine/detail', { id: graphId })
  assert.equal(graph.projectId, project.id)
  for (let i = 0; i < 40; i++) {
    const { run } = await api(page, url, 'engine/progress', { id })
    if (run.status === 'success') break
    assert.equal(run.status, 'running')
    await delay(250)
  }
  await click('刷新运行')
  await text(page, '运行结果 · 成功').waitFor()
}

const browser = await launch()
try {
  await withHost('dist-complete', async (url, _, runtime) => {
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const initial = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    const page = await browser.newPage({ viewport: { width: 360, height: 850 } })
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    const heading = name => page.getByRole('heading', { name, exact: true }).first().waitFor()
    const visit = id => page.goto(url + '/console/' + id)
    async function login(password) {
      await heading('登录')
      await field(page, '空间标识').fill('default')
      await field(page, '账号').fill('root')
      await field(page, '密码').fill(password)
      await button(page, '登录空间').click()
    }
    await visit('home')
    await login(initial)
    await heading('首次登录，建议修改初始密码')
    await noOverflow(page)
    await button(page, '跳过并进入工作台').click()
    await heading('工作台')
    await page.reload()
    await heading('工作台')
    assert.equal(await page.evaluate(() => document.cookie + JSON.stringify(localStorage) + JSON.stringify(sessionStorage)), '{}{}')
    const me = await api(page, url, 'me')
    assert.ok(me.member.installationRoot && !me.mustChange && !me.passwordChangeRecommended)
    assert.ok(me.permissions.includes('platform.audit') && me.permissions.includes('platform.modules'))
    assert.ok(!me.permissions.includes('products.create'))
    const auth = await api(page, url, 'iam/authorization')
    const role = auth.roles.find(r => r.builtin === 'installation_root')
    assert.deepEqual(role.permissions.slice().sort(), auth.permissions.map(p => p.id).sort())
    assert.equal(auth.limits.length, auth.permissions.length)
    await page.setViewportSize({ width: 1440, height: 960 })
    await visit('members')
    await text(page, '安装账号').waitFor()
    assert.equal(await button(page, '禁用').count(), 0)
    await visit('roles')
    await page.getByRole('button', { name: /安装超级管理员/ }).click()
    await text(page, 'root 专属，随安装包更新').waitFor()
    assert.equal(await button(page, '复制').count(), 0)
    await visit('grants')
    await page.getByText(/安装账号专属/).waitFor()
    assert.equal(await button(page, '撤回').count(), 0)

    await visit('modules')
    const catalog = page.getByRole('group', { name: 'catalog', exact: true })
    for (const action of ['启用', '停用', '启用']) {
      await button(catalog, '预检' + action).click()
      await page.getByRole('dialog').getByText(/影响所有空间/).waitFor()
      await button(page, '确认' + action).click()
      await text(catalog, '已' + action).waitFor()
    }
    await enable(page, url, 'nodes', 'identity', 'products', 'licenses')
    // Exercise actual node coordinates from the complete installation, including
    // the two dimensions that both contain the opaque node ID.
    const viewer = await browser.newPage()
    const visitor = await member(page, viewer, url, 'observer', '设备值班员', 'default')
    const definition = await api(page, url, 'nodes/types/publish', {
      definition: { name: '照明控制器', kind: 'device', schema: { properties: [], events: [], actions: [] } },
    })
    const add = name => api(page, url, 'nodes/save', {
      change: { action: 'create', name, typeId: definition.id, version: 1, endpoints: [] },
    })
    const selected = await add('门厅灯')
    const outside = await add(selected.name)
    await api(page, url, 'iam/roles', { name: '设备查看员', permissions: ['nodes.read'] })
    await page.setViewportSize({ width: 390, height: 844 })
    await visit('grant-groups')
    await button(page, '新建授权组').click()
    await field(page, '组名称').fill('门厅值班')
    await choose(page, '资源角色', '设备查看员')
    await choose(page, '组成员', '设备值班员 · observer')
    await page.keyboard.press('Escape')
    await choose(page, '项目', 'inventory')
    await choose(page, '环境', 'device')
    await choose(page, '节点', '门厅灯 · ' + selected.id)
    assert.ok(await button(page, '添加范围').isEnabled())
    await verifyLamp(page, page, selected)
    await button(page, '添加范围').click()
    await verifyLamp(page, page, selected)
    await noOverflow(page)
    await button(page, '预览组授权').click()
    const preview = await settledDialog(page)
    await verifyLamp(page, preview, selected)
    await button(preview, '确认提交').click()
    await text(page, '新建授权组已完成，已记录审计。').waitFor()
    const group = (await api(page, url, 'iam/authorization')).groups.find(g => g.name === '门厅值班')
    assert.deepEqual(group.memberIds, [visitor.id])
    assert.deepEqual(group.scopes, [{ project: 'inventory', environment: 'device', node: selected.id, object: selected.id }])
    assert.equal((await api(viewer, url, 'nodes/detail', { id: selected.id })).id, selected.id)
    await api(viewer, url, 'nodes/detail', { id: outside.id }, 403)
    await noOverflow(page)
    await namedGrants(page, url, visitor, selected, outside)
    await api(viewer, url, 'nodes/detail', { id: outside.id }, 403)
    assert.equal((await api(viewer, url, 'nodes/detail', { id: selected.id })).id, selected.id)
    const project = await deliveryPrerequisites(page, url)
    await requestChecks(page, viewer, url, visitor, project)
    await viewer.close()
    await page.setViewportSize({ width: 1440, height: 960 })
    await projectDelivery(page, url, project)
    await visit('products')
    await button(page, '新建产品').click()
    await field(page, '产品名称').fill('个人订阅工具')
    await button(page, '保存').click()
    await button(page, '新建版本').waitFor()
    await visit('licenses')
    await heading('商业许可')
    await visit('spaces')
    await button(page, '新建空间').click()
    await settledDialog(page)
    await field(page, '空间标识').fill('other')
    await field(page, '空间名称').fill('第二空间')
    await button(page, '创建空间').click()
    await text(page, '第二空间').waitFor()
    const createProject = name => api(page, url, 'projects/apply', { change: { action: 'create', name } })
    const original = await createProject('原空间项目')
    await visit('projects?project=' + original.id)
    await identifier(page, original.id).waitFor()
    await visit('delivery?project=' + original.id + '&panel=releases')
    await button(page, '新建发布申请').click()
    const reason = field(page, '申请理由')
    await reason.fill('原空间待提交的草稿')
    await page.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name: '概览' }).click()
    await button(page, '继续编辑').click()
    await page.getByRole('dialog').waitFor({ state: 'hidden' })
    assert.equal(new URL(page.url()).searchParams.get('project'), original.id)
    assert.equal(await reason.inputValue(), '原空间待提交的草稿')
    await choose(page, '切换空间', '第二空间 · other')
    await button(page, '继续编辑').click()
    await page.getByRole('dialog').waitFor({ state: 'hidden' })
    assert.equal(await reason.inputValue(), '原空间待提交的草稿')
    await choose(page, '切换空间', '第二空间 · other')
    await button(page, '放弃并离开').click()
    await heading('工作台')
    assert.equal(new URL(page.url()).search, '')
    assert.equal(await reason.count(), 0)
    const other = await api(page, url, 'me')
    assert.equal(other.space.slug, 'other')
    assert.ok(other.member.installationRoot && other.permissions.includes('products.create'))
    const second = await createProject('第二空间项目')
    await page.getByRole('link', { name: '项目管理', exact: true }).click()
    await button(page, second.name).waitFor()
    assert.equal(await button(page, '预览删除').count(), 0)
    assert.equal(await text(page, original.id).count(), 0)
    assert.equal(await identifier(page, original.id).count(), 0)
    await button(page, second.name).click()
    await identifier(page, second.id).waitFor()
    assert.equal(new URL(page.url()).searchParams.get('project'), second.id)

    await visit('delivery?project=' + second.id + '&panel=releases')
    await button(page, '新建发布申请').click()
    assert.equal(await reason.inputValue(), '')
    assert.equal((await page.content()).includes(original.id), false)
    await button(page, '取消申请').click()
    await visit('security')
    await heading('个人安全')
    const next = secret()
    await field(page, '当前密码').fill(initial)
    await field(page, '新密码').fill(next)
    await field(page, '再次输入新密码').fill(next)
    await button(page, '更新密码并退出').click()
    await heading('登录')
    await runtime.restart()
    assert.equal(existsSync(file), false)
    await visit('home')
    await login(next)
    await heading('工作台')
    await button(page, '退出').click()
    await heading('登录')
    assert.deepEqual(errors, [])
    console.log('Installation root, optional password prompt, module lifecycle, product creation and space switching passed')
  }, undefined, 'complete')
} finally {
  await browser.close()
}
