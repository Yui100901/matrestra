import assert from 'node:assert/strict'
import { acknowledge, box, button, choose, noOverflow, settledDialog, text, verifyCopy } from './live.mjs'
import { requireSelection, selectSceneOption } from './scene-preview.mjs'

async function checkResponse(response, status, check) {
  assert.equal(response.status(), status)
  assert.equal(response.headers()['x-matrestra-scene-check'], check)
  const id = response.headers()['x-request-id']
  assert.ok(/^[A-Z2-7]{26}$/.test(id))
  if (status !== 200) {
    const error = await response.json()
    assert.deepEqual(Object.keys(error).sort(), ['code', 'requestId'])
    assert.equal(error.code, { 400: 'invalid_input', 403: 'permission_denied', 409: 'conflict' }[status])
    assert.ok(error.requestId === id)
  }
  return id
}

// A republished operation uses the new binding revision but begins with the old
// field list. Exercise a real template upgrade, including a concurrent rebind.
export async function checkProjection({ page, post, project, environment, viewer }, url) {
  const projectId = project.id
  const inputs = [{ key: 'flag', type: 'boolean', required: true },
    { key: 'level', type: 'number', required: true, minimum: 0, maximum: 10 }]
  const outputs = [{ key: 'done', type: 'boolean', required: true }]
  // Defaults allow the same pinned graph to run with no public inputs.
  const draft = { nodes: [
    { id: 'start', type: 'engine.start', version: 1, sources: ['API'], parameters: [
      { name: 'flag', kind: 'boolean', required: true, default: 'false' },
      { name: 'level', kind: 'number', required: true, default: '1' },
      { name: 'extra', kind: 'boolean', required: false, default: 'false' },
    ] },
    { id: 'end', type: 'engine.end', version: 1, inputs: [{ name: 'done', value: 'true' }],
      outputs: [{ name: 'done', kind: 'boolean', required: true }] },
  ], edges: [{ from: 'start', to: 'end' }] }
  const name = '版本对照'
  const { id, revision } = await post('engine/save', { name, draft })
  const { plan } = await post('engine/preview', { id, revision, name, draft })
  await post('engine/publish', { id, revision, digest: plan.digest })
  const define = async template => (await post('scenes/apply', { change: { action: 'template', template } })).template
  const update = async change => {
    const { token } = await post('scenes/review', { change })
    return post('scenes/apply', { change, token })
  }
  const first = await define({ projectId, name, roles: [], inputs, outputs })
  const { instance } = await post('scenes/apply', { change: { action: 'bind', instance: {
    projectId, name, environment: environment.id, templateId: first.id, templateVersion: 1, bindings: [],
  } } })
  const path = url + '/console/scenes?project=' + projectId + '&scene=' + instance.id
  await update({ action: 'publish', operation: {
    ref: { instanceId: instance.id, key: 'calc', version: 1 }, name, bindingRevision: 1,
    source: 'API', kind: 'flow', graphId: id, graphVersion: 1, entry: 'start', inputs, outputs,
    timeoutSeconds: 60, concurrency: 1, maxExpanded: 16,
  } })
  const second = await define({ ...first, inputs: [], outputs: [] })
  const current = await update({ action: 'bind', instance: { ...instance, templateVersion: second.version } })
  assert.equal(current.instance.revision, 2)
  const requests = [], errors = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('request', req => {
    if (/\/scenes\/(preview|review|apply)$/.test(new URL(req.url()).pathname)) requests.push(req)
  })
  const hint = '模板字段已变化，请核对并移除失效的开放字段，再按需重新选择。'
  await page.goto(path)
  await button(page, '编辑新版操作').click()
  await requireSelection(page, hint)
  await button(page, '移除失效的开放输入').click()
  await requireSelection(page, hint)
  await button(page, '移除失效的开放输出').click()
  assert.equal(requests.length, 0)
  await button(page, '预览变更').click()
  const dialog = await settledDialog(page)
  const clean = requests[0].postDataJSON().operation
  assert.deepEqual([clean.bindingRevision, clean.ref.version, clean.graphVersion, clean.inputs, clean.outputs],
    [2, 2, 1, [], []])
  // Isolated read-only controls. Hold the graph, entry and operation version fixed.
  const preview = (actor, operation) => actor.request.post(url + '/api/v1/scenes/preview', {
    data: { action: 'publish', operation }, maxRedirects: 0,
  })
  for (const [bindingRevision, input, output, status, check] of [
    [1, [], [], 409], [2, inputs, [], 400, 'template_inputs'], [2, [], outputs, 400, 'template_outputs'], [2, [], [], 200],
  ]) {
    const operation = { ...clean, bindingRevision, inputs: input, outputs: output }
    const response = await preview(page, operation)
    console.log('scene projection control', bindingRevision, input.length, output.length, status,
      await checkResponse(response, status, check))
    if (check) await checkResponse(await preview(viewer, operation), 403)
  }
  await viewer.close()

  // Another editor changes the binding after the preview. No request mutation.
  const third = await define({ ...second, inputs: [{ key: 'flag', type: 'number', required: true },
    { ...inputs[1], maximum: 20 }, { key: 'extra', type: 'boolean' }],
    outputs: [...outputs, { key: 'unused', type: 'boolean' }] })
  await update({ action: 'bind', instance: { ...current.instance, templateVersion: third.version } })
  const incompatible = { ...clean, bindingRevision: 3, inputs: [third.inputs[0]] }
  await checkResponse(await preview(page, incompatible), 400, 'graph_contract')
  const [conflict] = await Promise.all([
    page.waitForResponse('**/api/v1/scenes/review'), button(dialog, '确认执行').click(),
  ])
  const reviewId = await checkResponse(conflict, 409)
  const previewId = await checkResponse(await requests[0].response(), 200)
  console.log('scene projection stale review 409', reviewId)
  assert.ok(JSON.stringify(conflict.request().postDataJSON().change) === requests[0].postData(),
    'stale review must use the original preview')
  await dialog.getByText(/内容已被修改/).waitFor()
  const panel = dialog.locator('details').filter({ hasText: '查看复核排查信息' })
  await text(panel, '查看复核排查信息').click()
  const raw = await panel.locator('pre').innerText()
  const info = JSON.parse(raw)
  assert.deepEqual([info.path, info.phase, info.status, info.code, info.validation, info.sequence],
    ['scenes/review', 'review', 409, 'conflict', null, 1])
  assert.ok(info.requestId === reviewId && info.previewRequestId === previewId && info.requestIdSource === 'matched')
  assert.ok(!raw.includes(instance.id) && !raw.includes(id) && !raw.includes(name) && !raw.includes('flag'))
  await verifyCopy(page, '复制排查信息', raw, panel)
  assert.ok(await button(dialog, '确认执行').isDisabled())
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  await button(page, '取消').click()
  await button(page, '放弃并离开').click()
  await button(page, '编辑新版操作').waitFor()
  assert.equal(requests.length, 2)

  // v3 restores the output, widens one input and changes the other's type.
  // Only the incompatible input is removed. Keep the old narrower limit.
  await page.reload()
  await button(page, '编辑新版操作').click()
  await requireSelection(page, hint)
  await text(page, '原字段 · flag · 必填 · 布尔').waitFor()
  await text(page, '当前模板 · flag · 必填 · 数值').waitFor()
  await text(page, '保留字段 · level').waitFor()
  assert.equal(await button(page, '移除失效的开放输出').count(), 0)
  await button(page, '移除失效的开放输入').click()
  for (const [label, option, issue] of [
    ['开放输入', 'flag · 必填 · 数值', '开放输入 flag 与固定入口不匹配，请移除该字段或重新选择流程。'],
    ['开放输出', 'unused · 选填 · 布尔', '开放输出 unused 与流程出口不匹配，请移除该字段或重新选择流程。'],
  ]) {
    await selectSceneOption(page, label, option)
    await requireSelection(page, issue)
    await choose(page, label, option, '')
    await box(page, label).press('Escape')
    await text(page, issue).waitFor({ state: 'hidden' })
  }
  await selectSceneOption(page, '开放输入', 'extra · 选填 · 布尔')
  await button(page, '预览变更').click()
  await acknowledge(page, '/scenes/review')
  await text(page, '已发布 calc · v2').waitFor()
  assert.deepEqual(requests.map(r => new URL(r.url()).pathname.split('/').at(-1)),
    ['preview', 'review', 'preview', 'review', 'preview', 'apply'])
  assert.deepEqual(await Promise.all(requests.map(async r => (await r.response())?.status())), [200, 409, 200, 200, 200, 200])
  const change = requests[2].postDataJSON()
  for (const req of requests.slice(3)) {
    const data = req.postDataJSON()
    assert.ok(JSON.stringify(data.change ?? data) === JSON.stringify(change), 'draft changed after preview')
  }
  const rows = (await post('scenes/catalog', { id: projectId })).operations.filter(o => o.ref.instanceId === instance.id)
  assert.equal(rows.length, 2)
  const next = rows.find(o => o.ref.version === 2)
  assert.equal(next.bindingRevision, 3)
  assert.deepEqual(next.inputs.map(f => [f.key, f.type]), [['level', 'number'], ['extra', 'boolean']])
  assert.deepEqual([next.inputs[0].minimum, next.inputs[0].maximum], [0, 10])
  assert.deepEqual(next.outputs.map(f => [f.key, f.type]), [['done', 'boolean']])
  assert.deepEqual(errors, [])
  await noOverflow(page)
}
