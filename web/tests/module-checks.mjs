import assert from 'node:assert/strict'
import { existsSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check as checkbox, choose, enable, field, member, noOverflow, text, whole } from './live.mjs'
import { sensorModules } from './sensor-fixture.mjs'
import { exerciseChecks } from './module-recheck.mjs'
import { deviceChecks } from './module-device-checks.mjs'

async function checkLinks(admin, viewer, url, full) {
  const base = url + '/console/modules'
  const ai = base + '?module=ai&check='
  const git = base + '?module=delivery&check=git_sources'
  const current = admin.locator('main [role=group][aria-current=true]')
  let deniedReads = 0
  viewer.on('request', req => { if (new URL(req.url()).pathname === '/api/v1/modules') deniedReads++ })
  await viewer.goto(git)
  await text(viewer, '没有访问权限').waitFor()
  assert.equal(deniedReads, 0)
  assert.equal(await viewer.getByText(/MATRESTRA_GIT_SOURCES/).count(), 0)
  if (!full) {
    await admin.goto(git)
    await text(admin, '当前安装包未提供该自检项，请联系部署管理员核对。').waitFor()
    assert.equal(await current.count(), 0)
    assert.equal(await admin.getByText(/MATRESTRA_GIT_SOURCES/).count(), 0)
    await noOverflow(admin)
    return
  }
  // Let session readiness revalidate the catalog *after* the first focus.
  // Waiting for the response alone cannot detect the subsequent DOM replacement.
  const gate = Promise.withResolvers()
  const stream = '**/api/v1/me/events'
  await admin.route(stream, async route => { await gate.promise; await route.continue() }, { times: 1 })
  const afterCheck = async trigger => {
    const next = admin.waitForResponse('**/api/v1/modules')
    await trigger()
    await (await next).finished()
    await admin.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  }
  try {
    await admin.goto(git)
    await current.and(admin.locator(':focus')).waitFor()
    await afterCheck(() => gate.resolve())
    await current.and(admin.locator(':focus')).waitFor()
    const box = await current.boundingBox()
    assert.ok(box && box.y < admin.viewportSize().height && box.y + box.height > 0)
  } finally {
    gate.resolve()
    await admin.unroute(stream)
  }
  const refresh = button(admin, '刷新')
  await afterCheck(() => refresh.click())
  await current.waitFor()
  assert.ok(await refresh.evaluate(el => el === document.activeElement))
  for (const [check, variable, state] of [
    ['model_catalog', 'MATRESTRA_AI_MODELS', '1 项'],
    ['agent_file', 'MATRESTRA_AGENT_PATH', '已就绪'],
  ]) {
    await admin.goto(ai + check)
    await text(current, variable).waitFor()
    await text(current, state).waitFor()
    await admin.locator('main [aria-current=true]:focus').waitFor()
    assert.equal(await button(admin, '返回来源页').count(), 0)
    for (const value of ['private-model.invalid', 'worker.mjs']) assert.ok(!(await admin.content()).includes(value))
    await noOverflow(admin)
  }
  await choose(admin, '筛选模块状态', '已启用')
  await admin.waitForURL(base)
  await button(admin, '清空筛选').click()
  await button(admin, '刷新').click()
  await button(admin.getByRole('group', { name: 'ai', exact: true }), '查看自检').waitFor()
  assert.equal(await current.count(), 0)

  for (const query of ['module=delivery&check=model_catalog', 'module=ai&check=constructor',
    'module=ai&check=model_catalog&check=agent_file', 'module=ai&module=delivery&check=agent_file',
    'module=ai', 'check=agent_file', 'view=detail', 'module=ai&view=detail&view=detail',
    'module=ai&view=detail&check=agent_file', 'module=ai&check=model_catalog&return=private-value']) {
    await admin.goto(base + '?' + query)
    await text(admin, '自检链接不明确，请重新选择模块。').waitFor()
    await admin.waitForURL(base)
    assert.equal(await field(admin, '查找模块').inputValue(), '')
    assert.equal(await current.count(), 0)
    assert.equal(await button(admin, '收起自检').count(), 0)
    assert.ok(!(await admin.content()).includes('private-value'))
  }
}

const browser = await launch()
try {
  await deviceChecks(browser)
  for (const tag of ['sensors', 'complete']) {
    const full = tag === 'complete'
    await withHost('dist-' + tag, async (url, code, runtime) => {
      const admin = await browser.newPage({ viewport: { width: 320, height: 854 } })
      const viewer = await browser.newPage({ viewport: { width: 390, height: 860 } })
      admin.setDefaultTimeout(10000)
      viewer.setDefaultTimeout(10000)
      const errors = []
      for (const page of [admin, viewer]) page.on('pageerror', e => errors.push(e.name))
      const invoked = join(runtime.root, 'unexpected')
      if (full) writeFileSync(join(runtime.root, 'worker.mjs'), "import { writeFileSync } from 'node:fs';writeFileSync('unexpected','called')")
      await bootstrap(admin, url, code)
      const observer = await member(admin, viewer, url, 'support', '值班支持')
      await api(viewer, url, 'modules', undefined, 403)
      const original = await api(admin, url, 'modules')
      const flags = original.find(v => v.id === 'https').checks
      assert.deepEqual(flags, [{ code: 'device_listener', ready: !full }])
      for (const m of original) for (const c of m.checks ?? []) {
        assert.ok(Object.keys(c).every(k => ['code', 'ready', 'count'].includes(k)))
        assert.equal(typeof c.ready, 'boolean')
        if ('count' in c) assert.ok(Number.isSafeInteger(c.count) && c.count >= 0)
      }
      const platform = original.find(v => v.id === 'platform')
      assert.deepEqual(platform.checks.map(c => c.count), [0, 0, 0])
      const serialized = JSON.stringify(original)
      for (const secret of ['127.0.0.1', 'private-model.invalid', 'worker.mjs', 'server.pem', runtime.root])
        assert.equal(serialized.includes(secret), false)
      const requests = []
      admin.on('request', req => {
        const path = new URL(req.url()).pathname
        if (path.startsWith('/api/') && (req.method() !== 'GET' || /^\/api\/v1\/(ai|services|devices)(\/|$)/.test(path))) requests.push(path)
      })
      await checkLinks(admin, viewer, url, full)
      if (full) await exerciseChecks(admin, viewer, url, observer, runtime)
      await admin.goto(url + '/console/modules')
      const group = (page, id) => page.getByRole('group', { name: id, exact: true })
      const diagnostic = async (page, keyword, id) => {
        await field(page, '查找模块').fill(keyword)
        const row = group(page, id)
        await button(row, '查看自检').click()
        await text(row, '运行条件').waitFor()
        return row
      }
      await button(admin, '宿主配置自检').click()
      const core = group(admin, 'platform')
      await core.getByRole('region', { name: '宿主配置概览' }).waitFor()
      await core.getByRole('region', { name: '当前空间待核对项目' }).waitFor()
      const offline = core.getByRole('region', { name: '离线运维指引' })
      for (const command of ['backup verify', 'reconcile list', 'archive-module', 'adopt-permission'])
        await text(offline, command).waitFor()
      await noOverflow(admin)
      const actions = await diagnostic(admin, 'MATRESTRA_GATEWAYS', 'actions')
      await actions.getByText(/MATRESTRA_GATEWAY_CERT/).waitFor()
      if (full) {
        const delivery = await diagnostic(admin, 'MATRESTRA_BUILD_HOSTS', 'delivery')
        await text(delivery, 'MATRESTRA_GIT_SOURCES').waitFor()
        await text(delivery, 'MATRESTRA_DEPLOY_HOSTS').waitFor()
        await noOverflow(admin)
        const containers = await diagnostic(admin, '容器主机', 'containers')
        await text(containers, 'MATRESTRA_CONTAINER_HOSTS').waitFor()
        const ops = await diagnostic(admin, 'MATRESTRA_OPS_COMMANDS', 'ops')
        await text(ops, 'MATRESTRA_OPS_ROOT').waitFor()
        await text(ops, 'MATRESTRA_OPS_LIFECYCLE').waitFor()
        await ops.getByText(/数量包含内置命令/).waitFor()
        assert.equal(original.find(v => v.id === 'ops').checks.find(c => c.code === 'ops_commands').count, 3)
        assert.equal(original.find(v => v.id === 'ai').checks.find(c => c.code === 'model_catalog').count, 1)
        await noOverflow(admin)
      }
      const channel = await diagnostic(admin, '短连接', 'https')
      await channel.getByText(full ? /设备入口未就绪。.*检查 HTTPS\/WSS 监听和证书/ : /设备 TLS 监听已启动/).waitFor()
      await noOverflow(admin)
      const details = channel.getByRole('region', { name: '模块详情' })
      await details.getByText(/已安装 · 修订/).waitFor()
      await text(details, '启停影响所有空间').waitFor()
      assert.equal(new URL(admin.url()).search, '?module=https&view=detail')
      await button(details, '设备身份 · 未启用').click()
      await text(group(admin, 'identity'), '可选接入通道').waitFor()
      await admin.locator('[role="group"][aria-label="identity"]:focus').waitFor()
      const query = field(admin, '查找模块')
      await admin.goBack()
      await button(channel, '收起自检').waitFor()
      assert.equal(await query.inputValue(), '短连接')
      await channel.and(admin.locator(':focus')).waitFor()
      await admin.reload()
      await button(channel, '收起自检').waitFor()
      assert.equal(await admin.getByRole('region', { name: '模块详情' }).count(), 1)
      await admin.goto(url + '/console/modules?module=missing&view=detail')
      await text(admin, '指定模块当前不可见，请重新选择模块。').waitFor()
      assert.equal(await admin.getByRole('region', { name: '模块详情' }).count(), 0)
      await query.fill('无此功能zz')
      await admin.getByText(/没有匹配的模块/).waitFor()
      await query.fill('hTtPs')
      await group(admin, 'https').waitFor()
      await choose(admin, '筛选模块状态', '已停用')
      assert.equal(await group(admin, 'platform').count(), 0)
      await button(admin, '清空筛选').click()
      assert.equal(await query.inputValue(), '')
      await group(admin, 'platform').waitFor()
      assert.equal(await button(admin, '清空筛选').count(), 0)
      for (const [word, id] of [['设备观测', 'telemetry'], ['设备 上报', 'telemetry'], ['设备认证', 'identity'],
        ['节点清单', 'nodes'], ['单控', 'actions']]) {
        await query.fill(word)
        const module = group(admin, id)
        await module.waitFor()
        assert.equal(await module.getByRole('link').count(), 0)
      }
      const nodeCheck = await diagnostic(admin, '导入', 'nodes')
      await text(nodeCheck, '命中功能 · 表格导入新增节点').waitFor()
      if (full) {
        const ids = await admin.locator('main [role=group][aria-label]').evaluateAll(rows => rows.map(row => row.ariaLabel))
        assert.equal(ids.filter(id => id === 'nodes' || id === 'ssh').join(','), 'nodes,ssh')
        await text(group(admin, 'ssh'), '关联菜单 · 节点清单（导入）').waitFor()
        assert.equal(await group(admin, 'ssh').getByRole('link').count(), 0)
      }
      await nodeCheck.getByRole('article', { name: '表格导入新增节点' }).getByText(/nodes.import/).waitFor()
      await nodeCheck.getByText(/模块和依赖启用后再检查/).first().waitFor()
      const docs = await diagnostic(admin, '附件', 'catalog')
      await text(docs, '命中功能 · 查看资料和下载附件').waitFor()
      await docs.getByRole('article', { name: '查看资料和下载附件' }).getByText(/catalog.docs/).waitFor()
      await query.fill('catalog.docs_edit')
      await text(group(admin, 'catalog'), '命中权限 · catalog.docs_edit').waitFor()
      await query.fill('设备 短连接')
      await group(admin, 'https').getByText(/命中说明/).waitFor()
      await query.fill('项目配置')
      await text(admin, '命中功能 · 查看项目配置和环境配置').waitFor()
      if (full) {
        await button(group(admin, 'projects'), '查看自检').click()
        await group(admin, 'projects').getByText(/依赖未就绪/).waitFor()
      } else {
        await text(admin.locator('#workspace'), '未安装').waitFor()
        await admin.getByText(/查看项目配置和环境配置.*projects.settings/).waitFor()
      }
      await noOverflow(admin)
      await query.fill('群控')
      if (full) {
        await group(admin, 'batches').getByText(/相关菜单 · 群组控制/).waitFor()
        await query.fill('群组控制')
        await group(admin, 'batches').waitFor()
        await query.fill('计划周历')
        for (const id of ['ops', 'engine', 'services']) await group(admin, id).waitFor()
        await query.fill('代码交付')
        await group(admin, 'delivery').waitFor()
        const ai = await diagnostic(admin, '模型对话', 'ai')
        await ai.getByText(/已找到适配器文件/).waitFor()
        await ai.getByText(/已加载模型目录/).waitFor()
        const service = await diagnostic(admin, '服务监控', 'services')
        await service.getByText(/使用默认网络策略/).waitFor()
        const mqtt = await diagnostic(admin, '消息代理', 'mqtt')
        await mqtt.getByText(/未配置 MQTT/).waitFor()
        await noOverflow(admin)
      } else {
        await text(admin.locator('#workspace'), '未安装').waitFor()
        assert.equal(await group(admin, 'batches').count(), 0)
        assert.equal(await button(admin, '预检启用').count(), 0)
        await query.fill('模型对话')
        await text(admin.locator('#workspace'), '未安装').waitFor()
        assert.equal(await button(admin, '预检启用').count(), 0)
        await noOverflow(admin)
      }
      assert.deepEqual(requests, [])
      assert.deepEqual(await api(admin, url, 'modules'), original)
      if (full) {
        await enable(admin, url, 'vault', 'engine', 'ai', 'catalog', 'services')
        await assign(admin, url, observer.id, '平台模块检查', ['platform.modules'])
        await assign(admin, url, observer.id, '可用手工入口', ['engine.read', 'services.read'])
        await viewer.goto(url + '/console/modules')
        const service = await diagnostic(viewer, '采集来源', 'services')
        await service.getByText(/当前没有可见服务/).waitFor()
        const ai = await diagnostic(viewer, 'AI', 'ai')
        await ai.getByText(/当前没有可直接打开的业务入口/).waitFor()
        await ai.getByRole('link', { name: '手动编辑执行图' }).click()
        await viewer.waitForURL(url + '/console/engine')
        await noOverflow(viewer)
        await admin.reload()
        const vault = await diagnostic(admin, '凭据库', 'vault')
        await button(vault, '预检停用').click()
        const dialog = admin.getByRole('dialog')
        await dialog.getByText(/阻塞项 · ai/).waitFor()
        assert.ok(await button(dialog, '确认停用').isDisabled())
        await button(dialog, '取消').click()
        assert.ok(!existsSync(invoked), 'checking local readiness must not launch the adapter')
        await enable(admin, url, ...sensorModules.filter(id => id !== 'catalog'), 'actions', 'batches')
        await viewer.goto(url + '/console/modules')
        const restricted = await diagnostic(viewer, '表格导入', 'nodes')
        await restricted.getByText(/仅核对本人/).waitFor()
        await restricted.getByText(/无角色管理权限/).first().waitFor()
        assert.equal(await viewer.getByRole('combobox', { name: '核对成员' }).count(), 0)
        await assign(admin, url, observer.id, '表格新增', ['nodes.types', 'nodes.create', 'nodes.import'])
        await admin.reload()
        const check = await diagnostic(admin, '表格导入', 'nodes')
        const feature = check.getByRole('article', { name: '表格导入新增节点' })
        await feature.getByText(/具备所需委派上限/).waitFor()
        await feature.getByText(/本人业务权限 · 尚未授权/).waitFor()
        await choose(admin, '核对成员', '值班支持 · support')
        await feature.getByText(/所选成员业务权限 · 可用/).waitFor()
        await check.getByRole('article', { name: '导入改名和导出清单' }).getByText(/未见完整授权/).waitFor()
        await noOverflow(admin)
        await viewer.setViewportSize({ width: 1280, height: 844 })
        await viewer.goto(url + '/console/home')
        const nav = viewer.getByRole('navigation', { name: '功能导航' })
        const menu = field(nav, '查找菜单')
        await menu.fill('群控')
        await text(nav, '没有匹配的功能').waitFor()
        assert.equal(await nav.getByRole('link').count(), 0)
        await assign(admin, url, observer.id, '查看设备记录', ['identity.read', 'telemetry.read', 'actions.read', 'batches.read'])
        await viewer.reload()
        for (const [word, label] of [['设备认证', '设备接入'], ['单控', '设备动作'], ['遥测', '设备观测'],
          ['设备 上报', '设备观测'], ['群控', '群组控制']]) {
          await menu.fill(word)
          await nav.getByRole('link', { name: label, exact: true }).waitFor()
          assert.equal(await nav.getByRole('link').count(), 1)
        }
        await menu.press('Enter')
        await viewer.waitForURL(url + '/console/batches')
        assert.equal(await menu.inputValue(), '')
        await noOverflow(viewer)
        await enable(admin, url, 'projects')
        await assign(admin, url, observer.id, '受限角色设计', ['iam.roles'])
        await viewer.setViewportSize({ width: 320, height: 830 })
        async function defaults() {
          await viewer.goto(url + '/console/roles')
          await button(viewer, '新建角色').click()
          const filter = field(viewer, '搜索权限')
          const section = group(viewer, 'projects')
          await filter.fill('projects.defaults')
          await checkbox(viewer, '查看空间默认配置').waitFor()
          assert.equal(await checkbox(viewer, '发布空间默认配置').count(), 0)
          // A full permission ID selects only that point. A shared prefix
          // still exercises the two sibling permissions and their limits.
          await filter.fill('projects.default')
          return section
        }
        const restrictedGroup = await defaults()
        await text(restrictedGroup, '匹配 2 · 可选 0 · 已选 0 · 不可委派 2').waitFor()
        assert.equal(await restrictedGroup.getByText(/不可委派 · 未取得此版本的委派上限/).count(), 2)
        assert.ok(await checkbox(viewer, '选择当前筛选的 projects').isDisabled())
        await text(viewer, '2 项当前不可委派 · 查看处理方法').click()
        await viewer.getByText(/adopt-permission/).waitFor()
        await checkbox(viewer, '仅高风险').check()
        await text(restrictedGroup, '匹配 1 · 可选 0 · 已选 0 · 不可委派 1').waitFor()
        await noOverflow(viewer)
        await button(viewer, '取消编辑').click()
        await api(admin, url, 'iam/delegation', { memberId: observer.id, permission: 'projects.defaults', scope: whole })
        const partial = await defaults()
        await text(partial, '匹配 2 · 可选 1 · 已选 0 · 不可委派 1').waitFor()
        await checkbox(viewer, '选择当前筛选的 projects').press('Space')
        await text(partial, '匹配 2 · 可选 1 · 已选 1 · 不可委派 1').waitFor()
        assert.ok(await checkbox(viewer, '查看空间默认配置').isChecked())
        assert.ok(await checkbox(viewer, '发布空间默认配置').isDisabled())
        await checkbox(viewer, '仅已选').check()
        await text(partial, '匹配 1 · 可选 1 · 已选 1 · 不可委派 0').waitFor()
        await noOverflow(viewer)
      }
      assert.deepEqual(errors, [])
      console.log(tag, 'read-only diagnostics, search, dependency navigation and narrow layout passed')
      await admin.close()
      await viewer.close()
    }, run => run('setup-code'), tag, { devices: !full, agent: full ? { node: process.execPath,
      models: [{ id: 'local', model: 'example', endpoint: 'https://private-model.invalid/v1/chat/completions', timeoutMs: 5000 }] } : undefined })
  }
} finally {
  await browser.close()
}
