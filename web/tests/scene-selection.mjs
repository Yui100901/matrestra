import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, box, button, enable, field, member, settledDialog, settledMenu, text } from './live.mjs'
import { requireSelection, selectSceneOption } from './scene-preview.mjs'
import { previewFailures, proxyFailures } from './scene-failure.mjs'
import { checkProjection } from './scene-projection.mjs'
import { checkChildren } from './scene-children.mjs'
import { layouts } from './scene-replay.mjs'
import { commands } from './commerce.mjs'
import { sensorSchema } from './sensor-fixture.mjs'

async function scene(browser, url, code, devices) {
  const admin = await browser.newPage()
  const page = await browser.newPage({ viewport: layouts[0] })
  page.setDefaultTimeout(12000)
  await bootstrap(admin, url, code)
  await enable(admin, url, 'catalog', devices ? 'nodes' : 'engine', 'projects', 'scenes')
  const owner = await member(admin, page, url, 'designer', '设计员')
  const extra = devices
    ? ['nodes.types','nodes.define','nodes.create','nodes.read','projects.inspect','projects.link','catalog.read']
    : ['engine.create','engine.read','engine.edit','engine.run','engine.rules','engine.publish','scenes.run']
  await assign(admin, url, owner.id, '场景设计', ['projects.read','projects.manage','projects.create','scenes.read',
    'scenes.define','scenes.bind','scenes.publish','scenes.automate',...extra])
  const post = (path, data) => api(page, url, path, data)
  const save = commands(page, url, owner.password)
  const { id, revision } = await post('projects/apply', { change: { action: 'create', name: '总部' } })
  const project = await post('projects/apply', { change: { action: 'environment', name: '东区', projectId: id, revision } })
  const detail = () => post('projects/detail', { id })
  const [environment] = (await detail()).environments
  async function instance(roles = [], bindings = []) {
    const { template } = await post('scenes/apply', { change: { action: 'template', template: {
      projectId: id, name: '会议室', roles, inputs: [], outputs: [],
    } } })
    const { instance } = await post('scenes/apply', { change: { action: 'bind', instance: {
      name: '甲室', projectId: id, environment: environment.id, templateId: template.id, templateVersion: 1, bindings,
    } } })
    return url + '/console/scenes?project=' + id + '&scene=' + instance.id
  }
  const viewer = devices ? undefined : await browser.newPage()
  if (viewer) {
    const reader = await member(admin, viewer, url, 'viewer', '查看员')
    await assign(admin, url, reader.id, '只读查看', ['projects.read', 'scenes.read'])
  }
  await admin.close()
  const steps = [], errors = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('request', req => {
    const path = new URL(req.url()).pathname
    if (/\/scenes\/(preview|review|apply)$/.test(path)) steps.push(req)
  })
  async function confirm() {
    assert.equal(steps.length, 0)
    await previewFailures(page)
    assert.deepEqual(steps.map(r => new URL(r.url()).pathname.split('/').at(-1)), ['preview','preview','review','preview'])
    assert.deepEqual(await Promise.all(steps.map(async req => (await req.response())?.status())), [400, 200, 200, 409])
    const draft = steps[1].postData()
    assert.ok(draft && JSON.stringify(steps[2].postDataJSON().change) === draft && steps[3].postData() === draft,
      'preview, review and failed recheck must all describe the same change')
    steps.length = 0
    if (!devices) {
      await proxyFailures(page)
      assert.deepEqual(steps.map(r => new URL(r.url()).pathname.split('/').at(-1)), ['preview','preview','preview'])
      steps.length = 0
    }
    await button(page, '预览变更').click()
    await settledDialog(page)
    await acknowledge(page, '/scenes/review')
    assert.deepEqual(steps.map(r => new URL(r.url()).pathname.split('/').at(-1)), ['preview','review','preview','apply'])
    const original = steps[0].postDataJSON()
    for (const req of steps) {
      assert.equal((await req.response())?.status(), 200)
      const input = req.postDataJSON()
      assert.ok(JSON.stringify(input.change ?? input) === JSON.stringify(original), 'review and apply must match the draft')
    }
    assert.deepEqual(errors, [])
    return original
  }
  return { page, project, environment, save, post, detail, instance, confirm, viewer }
}

// Keep one handler until every held response is delivered. Expiring the route on
// the second match can let Chromium deliver the still-blocked first response.
async function hold(page, path, count = 1) {
  const pattern = '**/api/v1/' + path
  const gates = Array.from({ length: count }, () => Promise.withResolvers())
  const received = new Set()
  const record = response => received.add(response.request())
  page.on('response', record)
  let next = 0
  await page.route(pattern, async route => {
    const gate = gates[next++]
    if (!gate) return route.continue()
    const response = await route.fetch()
    await gate.promise
    await route.fulfill({ response })
  })
  return {
    async start(action) {
      const [request] = await Promise.all([page.waitForRequest(pattern), action()])
      return request
    },
    async release(i, request) {
      assert.ok(!received.has(request), 'held response arrived early')
      gates[i].resolve()
      assert.equal((await request.response())?.status(), 200)
    },
    async close() {
      for (const gate of gates) gate.resolve()
      await page.unrouteAll({ behavior: 'wait' })
      page.off('response', record)
      assert.ok(next <= count, 'unexpected additional reads')
    },
  }
}

async function rebind(browser, url, code) {
  const { page, project, environment, save, post, detail, instance, confirm } = await scene(browser, url, code, true)
  const def = await post('nodes/types/publish', { definition: { name: '灯具', kind: 'device', schema: sensorSchema } })
  const fields = ['property.brightness']
  let revision = project.revision
  const create = name => post('nodes/save', { change: { action: 'create', typeId: def.id, version: 1, name, endpoints: [] } })
  const a = await create('一号灯'), b = await create('二号灯')
  for (const [node, entry] of [[a, 'panel'], [a, 'other'], [b, 'panel']]) {
    const result = await save('projects', { action: 'link', projectId: project.id, revision, environment: environment.id,
      environmentRevision: environment.revision, target: node.id, targetRevision: node.revision, fields, entry })
    revision = result.revision
  }
  const links = (await detail()).references
  const role = { key: 'lamp', count: 2, typeId: def.id, capability: 1, fields }
  const bindings = [a, b].map(node => ({ role: role.key, target: node.id, targetRevision: node.revision,
    reference: links.find(l => l.resource.id === node.id && l.entry === 'panel').id, entry: 'panel' }))
  const path = await instance([role], bindings)
  await post('scenes/apply', { change: { action: 'template', template: {
    projectId: project.id, name: '大会议室', roles: [{ ...role, count: 3 }], inputs: [], outputs: [],
  } } })
  const selected = box(page, '绑定 lamp')
  await page.goto(path)
  const read = await hold(page, 'nodes')
  try {
    const pending = await read.start(() => button(page, '编辑绑定').click())
    await text(page, 'lamp · v1 · 已绑定 2 / 2 台').waitFor()
    await selected.press('Backspace')
    await requireSelection(page, '请为角色 lamp 绑定 2 台设备，当前已选 1 台。')
    await read.release(0, pending)
  } finally { await read.close() }
  await text(page, '一号灯 · panel').first().waitFor()
  // Two project entries can refer to one physical device. Both must be usable, never together.
  if (await selected.getAttribute('aria-expanded') !== 'true') await selected.press('Enter')
  const menu = await settledMenu(page, selected, '绑定 lamp')
  await text(menu, '二号灯 · panel').first().waitFor()
  assert.equal(await text(menu, '一号灯 · other').count(), 0)
  await selected.press('Escape')
  await selectSceneOption(page, '模板版本', '大会议室 · v1')
  await text(page, '可选设备不足。请到项目管理核对引用、字段、设备版本和读取权限。').waitFor()
  await requireSelection(page, '请为角色 lamp 绑定 3 台设备，当前已选 0 台。')
  await selectSceneOption(page, '模板版本', '会议室 · v1')
  assert.equal(await page.getByText(/可选设备不足/).count(), 0)
  await requireSelection(page, '请为角色 lamp 绑定 2 台设备，当前已选 0 台。')
  await selectSceneOption(page, '绑定 lamp', '一号灯 · other')
  await requireSelection(page, '请为角色 lamp 绑定 2 台设备，当前已选 1 台。')
  await selectSceneOption(page, '绑定 lamp', '二号灯 · panel')
  await text(page, 'lamp · v1 · 已绑定 2 / 2 台').waitFor()
  await field(page, '实例名称').fill('甲室 ')
  await requireSelection(page, '实例名称首尾不能有空白字符。')
  await field(page, '实例名称').fill('甲室')
  const { instance: result } = await confirm()
  assert.equal(result.bindings.length, 2)
  assert.ok(result.bindings.some(v => v.target === a.id && v.entry === 'other'))
  assert.ok(result.bindings.some(v => v.target === b.id && v.entry === 'panel'))
  await page.close()
}

async function pin(browser, url, code) {
  const fixture = await scene(browser, url, code, false)
  const { page, post, instance, confirm } = fixture
  const name = '本地计算'
  let graph = {}
  for (const entry of ['previous', 'start']) {
    const draft = { nodes: [{ id: entry, type: 'engine.start', version: 1, sources: ['API'] },
      { id: 'end', type: 'engine.end', version: 1 }], edges: [{ from: entry, to: 'end' }] }
    const { id, revision } = await post('engine/save', { ...graph, name, draft })
    graph = { id, revision }
    const { plan } = await post('engine/preview', { ...graph, name, draft })
    await post('engine/publish', { ...graph, digest: plan.digest })
  }
  await page.goto(await instance())
  await button(page, '新建操作').click()
  await field(page, '操作标识').fill('meeting')
  await field(page, '操作名称').fill('会议模式')
  await selectSceneOption(page, '固定流程', '本地计算 · 最新 v2')
  await selectSceneOption(page, '固定入口', 'start')
  const version = field(page, '流程版本')
  const entry = box(page, '固定入口')
  const preview = button(page, '预览变更')
  const reads = await hold(page, 'engine/version', 2)
  try {
    const prior = await reads.start(() => version.fill('1'))
    const latest = await reads.start(() => version.fill('2'))
    assert.deepEqual([prior, latest].map(req => req.postDataJSON().version), [1, 2])
    assert.ok(await entry.isDisabled(), 'returning to v2 must wait for the new v2 response')
    assert.ok(await preview.isDisabled())
    await reads.release(1, latest)
    await selectSceneOption(page, '固定入口', 'start')
    await reads.release(0, prior)
  } finally { await reads.close() }
  await button(page, '添加子操作').click()
  await requireSelection(page, '请选择已授权的子操作版本，或移除未配置的子操作。')
  await button(page, '移除子操作').click()
  const { operation } = await confirm()
  assert.deepEqual(operation.children, [])
  assert.ok(operation.graphId === graph.id)
  assert.equal(operation.graphVersion, 2)
  assert.equal(operation.entry, 'start')
  await checkProjection(fixture, url)
  await checkChildren(fixture, url, operation.ref.instanceId, hold)
  await page.close()
}

const browser = await launch()
try {
  const paths = { iot: rebind, flows: pin }
  const tag = process.argv[2] || process.env.MATRESTRA_SCENE_PATH
  if (process.env.MATRESTRA_BIN) assert.ok(tag, 'Select the matching MATRESTRA_SCENE_PATH')
  for (const key of tag ? [tag] : Object.keys(paths)) {
    assert.ok(Object.hasOwn(paths, key))
    await withHost('dist-' + key, (url, code) => paths[key](browser, url, code), run => run('setup-code'), key)
    console.log('Scene selection, delayed reads and failed reviews passed for', key, 'at', layouts[0].width)
  }
} finally { await browser.close() }
