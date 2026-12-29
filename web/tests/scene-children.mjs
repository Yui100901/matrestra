import assert from 'node:assert/strict'
import { acknowledge, box, button, field, noOverflow, settledDialog, settledMenu, text } from './live.mjs'
import { requireSelection, selectSceneOption } from './scene-preview.mjs'

async function seed({ post, project }, instanceId) {
  const name = '跨项目计算'
  const draft = { nodes: [
    { id: 'start', type: 'engine.start', version: 1, sources: ['API', 'FLOW_CALL'],
      parameters: [{ name: 'flag', kind: 'boolean', required: true, default: 'false' }] },
    { id: 'end', type: 'engine.end', version: 1 },
  ], edges: [{ from: 'start', to: 'end' }] }
  const { id, revision } = await post('engine/save', { name, draft })
  const { plan } = await post('engine/preview', { id, revision, name, draft })
  await post('engine/publish', { id, revision, digest: plan.digest })
  const apply = async change => {
    const { token } = await post('scenes/review', { change })
    return post('scenes/apply', { change, token })
  }
  async function publish(target, key, timeoutSeconds, inputs) {
    const { operation } = await apply({ action: 'publish', operation: {
      ref: { instanceId: target, key, version: 1 }, name: key, bindingRevision: 1, source: 'FLOW_CALL',
      callerProject: project.id, kind: 'flow', graphId: id, graphVersion: 1, entry: 'start', inputs, outputs: [],
      timeoutSeconds, concurrency: 1, maxExpanded: 16,
    } })
    return operation.ref
  }
  const other = await post('projects/apply', { change: { action: 'create', name: '分部' } })
  const projectId = other.id
  await post('projects/apply', { change: { action: 'environment', name: '办公区', projectId, revision: other.revision } })
  const { environments } = await post('projects/detail', { id: projectId })
  const inputs = [{ key: 'flag', type: 'boolean', required: true }]
  const { template } = await post('scenes/apply', { change: { action: 'template', template: {
    name, projectId, roles: [], inputs, outputs: [],
  } } })
  const { instance } = await post('scenes/apply', { change: { action: 'bind', instance: {
    name: '乙室', projectId, environment: environments[0].id, templateId: template.id, templateVersion: 1, bindings: [],
  } } })
  const local = await publish(instanceId, 'near', 90, [])
  const remote = await publish(instance.id, 'far', 50, inputs)
  return { local, remote, apply }
}

async function second(page, label, value) {
  const control = box(page, label).nth(1)
  await control.scrollIntoViewIfNeeded()
  await control.press('Enter')
  const menu = await settledMenu(page, control, label)
  await text(menu.locator('.ant-select-item-option:visible'), value).click({ scroll: 'none' })
  await text(page.locator('.ant-select').filter({ has: box(page, label) }).nth(1), value).waitFor()
}

export async function checkChildren(fixture, url, instanceId, hold) {
  const { page, project, post } = fixture
  const { local, remote, apply } = await seed(fixture, instanceId)
  const requests = [], errors = []
  const path = url + '/console/scenes?project=' + project.id + '&scene=' + instanceId
  const select = (label, value) => selectSceneOption(page, label, value)
  const blocked = hint => requireSelection(page, hint)
  const key = field(page, '操作标识')
  const preview = button(page, '预览变更')
  page.on('pageerror', e => errors.push(e.name))
  page.on('request', req => {
    if (/\/scenes\/(preview|review|apply|invoke)$/.test(new URL(req.url()).pathname)) requests.push(req)
  })
  // Compare rejected proposals with the accepted payload without reviewing
  // them or printing any names, mappings, resource IDs or proof material.
  async function reject(operation, status = 400) {
    const response = await page.request.post(url + '/api/v1/scenes/preview', {
      data: { action: 'publish', operation }, maxRedirects: 0,
    })
    assert.equal(response.status(), status)
    const issue = await response.json()
    const id = response.headers()['x-request-id']
    assert.ok(/^[A-Z2-7]{26}$/.test(id) && id === issue.requestId)
    assert.equal(issue.code, status === 409 ? 'conflict' : 'invalid_input')
    console.log('Scene child control', status, id)
  }
  async function inspect(save = false) {
    assert.equal(requests.length, 0)
    const [reply] = await Promise.all([page.waitForResponse('**/api/v1/scenes/preview'), preview.click()])
    assert.equal(reply.status(), 200)
    const original = reply.request().postDataJSON()
    if (save) await acknowledge(page, '/scenes/review')
    else {
      const modal = await settledDialog(page)
      await button(modal, '取消').click()
      await modal.waitFor({ state: 'hidden' })
    }
    assert.deepEqual(requests.map(req => new URL(req.url()).pathname.split('/').at(-1)),
      save ? ['preview', 'review', 'preview', 'apply'] : ['preview'])
    const ids = new Set()
    for (const req of requests.splice(0)) {
      const response = await req.response()
      assert.equal(response?.status(), 200)
      const id = response.headers()['x-request-id']
      assert.ok(/^[A-Z2-7]{26}$/.test(id) && !ids.has(id))
      ids.add(id)
      const data = req.postDataJSON()
      assert.ok(JSON.stringify(data.change ?? data) === JSON.stringify(original), 'change diverged from preview')
    }
    console.log('Scene child accepted', original.operation.children.length, ...ids)
    return original.operation
  }

  await page.goto(path)
  await button(page, '新建操作').click()
  await key.fill('parent')
  await field(page, '操作名称').fill('联动')
  await select('调用来源', '上游项目操作')
  await select('固定流程', '跨项目计算 · 最新 v1')
  await select('固定入口', 'start')
  await blocked('请选择允许的上游项目。')
  await select('允许的上游项目', '总部')
  await reject({ ...await inspect(), callerProject: '' })
  await select('调用来源', '控制台')
  await select('固定入口', 'start')
  await key.fill('Bad-key')
  await blocked('操作标识须以小写字母开头，只含小写字母、数字或下划线，最长 48 位，不可使用场景保留名称。')
  await key.fill('parent')
  await field(page, '操作名称').fill('联动 ')
  await blocked('操作名称首尾不能有空白字符。')
  await field(page, '操作名称').fill('联动')
  await button(page, '添加子操作').click()
  await select('子操作版本', '甲室 · near · v1')
  await blocked('子操作时限为 90 秒，超过总时限，请调整总时限或改选子操作。')
  await field(page, '总时限').fill('90')
  await key.fill('near')
  await blocked('子操作不能引用同一实例下当前操作的任何版本，请重新选择或移除。')
  await key.fill('parent')
  const first = await inspect()
  await reject({ ...first, timeoutSeconds: 89 })
  await reject({ ...first, ref: { ...local, version: 2 } }, 409)

  // Deliver the initial project catalog for the second row last. Removing
  // the first row must retain the second row's project and required input.
  const read = await hold(page, 'scenes/catalog', 2)
  try {
    const previous = await read.start(() => button(page, '添加子操作').click())
    const next = await read.start(() => second(page, '被调用项目', '分部'))
    assert.ok(previous.postDataJSON().id !== next.postDataJSON().id)
    await read.release(1, next)
    await second(page, '子操作版本', '乙室 · far · v1')
    await read.release(0, previous)
  } finally { await read.close() }
  const hint = '请选择 flag 的取值方式。'
  await blocked(hint)
  await button(page, '移除子操作').first().click()
  await blocked(hint)
  await text(page.locator('.ant-select').filter({ has: box(page, '被调用项目') }), '分部').waitFor()
  await select('flag取值方式', '固定值')
  await select('flag固定值', 'false')
  const final = await inspect(true)
  await text(page, '已发布 parent · v1').waitFor()
  const [child] = final.children
  assert.equal(final.children.length, 1)
  assert.ok(child.operation.instanceId === remote.instanceId && child.operation.key === remote.key)
  assert.equal(child.operation.version, remote.version)
  assert.deepEqual(child.inputs, [{ key: 'flag', from: '', literalJson: 'false' }])
  const saved = (await post('scenes/catalog', { id: project.id })).operations.find(o => o.ref.key === 'parent')
  assert.ok(JSON.stringify(saved.children) === JSON.stringify(final.children), 'stored child differs from preview')
  await reject({ ...final, ref: { ...final.ref, version: 2 }, children: [{ ...child, inputs: [] }] })

  // A child from a visible instance has been disabled since the previous
  // publication. It must not be treated as an unknown cross-project pin.
  await apply({ action: 'publish', operation: { ...first, ref: { ...first.ref, key: 'local' } } })
  await apply({ action: 'disable', ref: local })
  await page.reload()
  const row = page.getByRole('article', { name: 'local · v1' })
  await button(row, '编辑新版操作').click()
  await blocked('所选子操作已停用、绑定已变化或不再允许当前项目调用，请重新选择或移除。')
  await button(page, '移除子操作').click()
  assert.equal((await inspect()).children.length, 0)
  await noOverflow(page)
  assert.deepEqual(errors, [])
  console.log('Scene child projects, delayed catalogs, required mappings, timeouts, cycles and disabled pins passed')
}
