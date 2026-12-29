import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, box, button, enable, field, member, noOverflow, settledMenu, text } from './live.mjs'
import { commands } from './commerce.mjs'
import { desktop } from './scene-replay.mjs'
import { requireSelection, selectSceneOption } from './scene-preview.mjs'
import { registrarPoints, sensorModules, sensorSchema } from './sensor-fixture.mjs'

const input = (key, maximum) => ({ key, type: 'integer', required: true, unit: '%', minimum: 0, maximum })
const source = key => ({ key, from: 'brightness', literalJson: '' })
const fixed = key => ({ key, from: '', literalJson: '55' })

async function fixture(browser, url, code) {
  const admin = await browser.newPage({ viewport: desktop })
  const page = await browser.newPage({ viewport: desktop })
  page.setDefaultTimeout(15000)
  await bootstrap(admin, url, code)
  await enable(admin, url, ...sensorModules, 'actions', 'batches', 'projects', 'scenes')
  const memberInfo = await member(admin, page, url, 'designer', '设计员')
  await assign(admin, url, memberInfo.id, '动作参数配置', [...registrarPoints, 'catalog.read', 'actions.read', 'actions.run',
    'projects.read', 'projects.manage', 'projects.create', 'projects.link', 'projects.inspect', 'projects.control',
    'projects.automate', 'scenes.read', 'scenes.define', 'scenes.bind', 'scenes.publish', 'scenes.automate'])
  await admin.close()
  const post = (path, data) => api(page, url, path, data)
  const save = commands(page, url, memberInfo.password)
  let project = await post('projects/apply', { change: { action: 'create', name: '办公区' } })
  const projectId = project.id
  project = await post('projects/apply', { change: { action: 'environment', name: '测试区', projectId, revision: project.revision } })
  const detail = () => post('projects/detail', { id: projectId })
  const [area] = (await detail()).environments
  const environment = area.id

  // Synthetic, unconnected nodes. Keep the role, action, type of value and
  // unit constant across replacements. No operation is ever invoked.
  async function lamp(name, key, maximum) {
    const properties = sensorSchema.properties.map(p => p.key === 'brightness' ? { ...p, key, maximum } : p)
    const schema = { ...sensorSchema, properties, actions: [{ key: 'dim', risk: 'normal', access: 'free',
      confirm: key, inputs: [input(key, maximum)], outputs: [] }] }
    const def = await post('nodes/types/publish', { definition: { name, kind: 'device', schema } })
    const node = await post('nodes/save', { change: { action: 'create', name, typeId: def.id, version: 1, endpoints: [] } })
    const fields = ['action.dim'], entry = 'panel'
    project = await save('projects', { action: 'link', projectId, revision: project.revision, environment,
      environmentRevision: area.revision, target: node.id, targetRevision: node.revision, fields, entry })
    const link = (await detail()).references.find(r => r.resource.id === node.id)
    return { role: { key: 'lamp', typeId: def.id, capability: 1, count: 1, fields },
      binding: { role: 'lamp', target: node.id, targetRevision: node.revision, reference: link.id, entry } }
  }
  const apply = (change, token) => post('scenes/apply', { change, token })
  async function bind(name, maximum, device, previous, outputs = []) {
    const { template } = await apply({ action: 'template', template: {
      ...previous?.template, name, projectId, roles: [device.role], inputs: [input('brightness', maximum)], outputs,
    } })
    const change = { action: 'bind', instance: { ...previous?.instance, name, projectId, environment,
      templateId: template.id, templateVersion: template.version, bindings: [device.binding] } }
    const review = previous && await post('scenes/review', { change })
    const { instance } = await apply(change, review?.token)
    await page.goto(url + '/console/scenes?project=' + projectId + '&scene=' + instance.id)
    await button(page, previous ? '编辑新版操作' : '新建操作').click()
    if (!previous) {
      await field(page, '操作名称').fill('调光')
      await field(page, '操作标识').fill('brightness')
      await selectSceneOption(page, '动作角色', 'lamp · 1 台')
      await selectSceneOption(page, '设备动作', 'dim')
    }
    return { template, instance }
  }
  return { page, lamp, bind, catalog: () => post('scenes/catalog', { id: projectId }) }
}

async function exercise(browser, url, code) {
  const { page, lamp, bind, catalog } = await fixture(browser, url, code)
  const requests = [], errors = [], accepted = new Set(), rejected = new Set()
  page.on('pageerror', e => errors.push(e.name))
  page.on('response', response => {
    if (response.status() >= 400 && new URL(response.url()).pathname.startsWith('/api/')) errors.push(response.status())
  })
  page.on('request', req => {
    if (/\/scenes\/(preview|review|apply|invoke)$/.test(new URL(req.url()).pathname)) requests.push(req)
  })
  const preview = button(page, '预览变更')
  async function selectFixed(key) {
    const name = key + '取值方式'
    const control = box(page, name)
    await control.scrollIntoViewIfNeeded()
    await control.press('Enter')
    const menu = await settledMenu(page, control, name)
    const choices = menu.locator('.ant-select-item-option:visible:not(.ant-select-item-option-disabled)')
    assert.equal(await text(choices, '引用 brightness').count(), 0)
    await text(choices, '固定值').click()
  }

  async function publish({ instance, template }, version, mapping, invalid = []) {
    assert.equal(requests.length, 0)
    const [response] = await Promise.all([page.waitForResponse('**/api/v1/scenes/preview'), preview.click()])
    assert.equal(response.status(), 200)
    const original = response.request().postDataJSON()
    const operation = original.operation
    assert.ok(operation.ref.instanceId === instance.id && operation.bindingRevision === instance.revision)
    assert.deepEqual([original.action, operation.kind, operation.ref.version, operation.inputs[0].maximum,
      operation.effects[0].role, operation.effects[0].action], ['publish', 'action', version, template.inputs[0].maximum, 'lamp', 'dim'])
    assert.deepEqual(operation.effects[0].inputs, [mapping])
    // Read-only controls while this version is still publishable. Each is
    // identical to the accepted preview except for the proposed input or output.
    assert.equal(operation.outputs?.length ?? 0, 0)
    const controls = invalid.map(inputs => ({ inputs, outputs: [] }))
    if (template.outputs?.length) controls.push({ inputs: [mapping], outputs: template.outputs })
    for (const { inputs, outputs } of controls) {
      const data = structuredClone(original)
      data.operation.effects[0].inputs = inputs
      data.operation.outputs = outputs
      const control = await page.request.post(url + '/api/v1/scenes/preview', { data, maxRedirects: 0 })
      assert.equal(control.status(), 400)
      const issue = await control.json(), id = control.headers()['x-request-id']
      assert.ok(issue.code === 'invalid_input' && /^[A-Z2-7]{26}$/.test(id) && issue.requestId === id)
      rejected.add(id)
    }
    await acknowledge(page, '/scenes/review')
    await text(page, '已发布 brightness · v' + version).waitFor()
    assert.deepEqual(requests.map(r => new URL(r.url()).pathname.split('/').at(-1)), ['preview', 'review', 'preview', 'apply'])
    for (const r of requests.splice(0)) {
      const reply = await r.response()
      assert.equal(reply?.status(), 200)
      const id = reply.headers()['x-request-id']
      assert.ok(/^[A-Z2-7]{26}$/.test(id))
      accepted.add(id)
      const sent = r.postDataJSON()
      assert.ok(JSON.stringify(sent.change ?? sent) === JSON.stringify(original), 'change differs from the accepted preview')
    }
    const saved = (await catalog()).operations.find(o => o.ref.instanceId === instance.id && o.ref.version === version)
    assert.equal(saved.bindingRevision, instance.revision)
    assert.deepEqual(saved.effects[0].inputs, [mapping])
    await noOverflow(page)
  }

  const a = await lamp('灯具甲', 'brightness', 100)
  const b = await lamp('灯具乙', 'level', 100)
  const c = await lamp('灯具丙', 'level', 90)
  const wide = await bind('范围对照', 110, a, undefined, [input('reported', 100)])
  assert.ok(await preview.isDisabled(), 'a wider source must not be mapped automatically')
  await requireSelection(page, '请选择 brightness 的取值方式。')
  await selectFixed('brightness')
  const invalid = [[source('brightness')]]
  for (const literalJson of ['', '110', 'NaN']) {
    await field(page, 'brightness固定值').fill(literalJson)
    await requireSelection(page, '请按当前参数要求填写 brightness 的固定值。')
    invalid.push([{ ...fixed('brightness'), literalJson }])
  }
  await field(page, 'brightness固定值').fill('55')
  await requireSelection(page, '设备动作不能提供开放输出 reported，请移除该字段或选择其他动作。')
  await box(page, '开放输出').press('Backspace')
  await publish(wide, 1, fixed('brightness'), invalid)

  // Compatible inputs still map automatically. Change only the target
  // type and its binding, leaving the public brightness input untouched.
  const first = await bind('替换对照', 100, a)
  await publish(first, 1, source('brightness'))
  const path = '**/api/v1/nodes/detail'
  const gate = Promise.withResolvers()
  await page.route(path, async route => {
    const response = await route.fetch({ maxRedirects: 0 })
    await gate.promise
    await route.fulfill({ response })
  }, { times: 1 })
  const remove = button(page, '移除失效的参数映射')
  let second
  try {
    const [request, upgraded] = await Promise.all([page.waitForRequest(path), bind('替换对照', 100, b, first)])
    second = upgraded
    await requireSelection(page, '正在读取动作参数…')
    assert.equal(await remove.count(), 0)
    gate.resolve()
    assert.equal((await request.response())?.status(), 200)
  } finally { gate.resolve() }
  await text(page, 'brightness ← brightness').waitFor()
  await selectSceneOption(page, 'level取值方式', '引用 brightness')
  await requireSelection(page, '目标已移除以下参数，请核对原映射。')
  await remove.click()
  await publish(second, 2, source('level'), [[source('brightness'), source('level')]])

  // A still-present target may accept a smaller range after replacement.
  const third = await bind('替换对照', 100, c, second)
  await requireSelection(page, '原引用 brightness 已不可用，请重新选择取值方式。')
  await selectFixed('level')
  await field(page, 'level固定值').fill('55')
  await publish(third, 3, fixed('level'), [[source('level')]])
  assert.deepEqual(errors, [])
  assert.deepEqual([accepted.size, rejected.size], [16, 7])
  await page.close()
  console.log('Scene arguments at', desktop.width, 'passed with', accepted.size, 'HTTP 200 responses and',
    rejected.size, 'isolated HTTP 400 controls')
}

export function checkSceneArguments(browser) {
  return withHost('dist-iot', (url, code) => exercise(browser, url, code), run => run('setup-code'), 'iot', { devices: true })
}

if (import.meta.main) {
  const browser = await launch()
  try { await checkSceneArguments(browser) } finally { await browser.close() }
}
