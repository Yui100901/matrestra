import assert from 'node:assert/strict'
import { acknowledge, api, button, settledDialog, text } from './live.mjs'
import { requireSelection, selectSceneOption } from './scene-preview.mjs'

// Reuse the original device, operation and public inputs. Change only the
// role's allowed capabilities, then its name, in two new template versions.
export async function checkChangedRole(page, url, id, post, save) {
  const catalog = () => post('scenes/catalog', { id })
  const { instances: [first], templates: [original], operations: [op] } = await catalog()
  const [binding] = first.bindings
  const [role] = original.roles
  const detail = () => post('projects/detail', { id })
  const { project, environments: [environment] } = await detail()
  const fields = ['property.brightness']
  await save('projects', { action: 'link', projectId: id, revision: project.revision, environment: environment.id,
    environmentRevision: environment.revision, target: binding.target, targetRevision: binding.targetRevision, fields, entry: 'display' })
  const link = (await detail()).references.find(r => r.entry === 'display')
  const path = url + '/console/scenes?project=' + id + '&scene=' + first.id
  let instance = first, template = original
  const writes = []
  page.on('request', req => {
    if (/\/scenes\/(preview|review|apply)$/.test(new URL(req.url()).pathname)) writes.push(req)
  })
  async function upgrade(next, replacement, warning) {
    template = (await post('scenes/apply', { change: { action: 'template', template: { ...template, roles: [next] } } })).template
    const change = { action: 'bind', instance: { ...instance, templateVersion: template.version, bindings: [replacement] } }
    const { token } = await post('scenes/review', { change })
    instance = (await post('scenes/apply', { change, token })).instance
    // A read-only control proves the old operation really is incompatible
    // even after updating the binding revision and operation version.
    const stale = { ...op, disabled: false, bindingRevision: instance.revision, ref: { ...op.ref, version: op.ref.version + 1 } }
    const problem = await api(page, url, 'scenes/preview', { action: 'publish', operation: stale }, 400)
    assert.equal(problem.code, 'invalid_input')
    await page.goto(path)
    await button(page, '编辑新版操作').click()
    await requireSelection(page, warning)
    assert.equal(writes.length, 0)
  }
  await upgrade({ ...role, fields }, { ...binding, entry: 'display', reference: link.id },
    '当前模板没有可用的单台动作，请改绑支持单台动作的模板。')
  await upgrade({ ...role, key: 'desk' }, { ...binding, role: 'desk' },
    '原设备角色已失效，请重新选择设备角色和动作。')
  await selectSceneOption(page, '动作角色', 'desk · 1 台')
  await requireSelection(page, '请先选择动作角色与设备动作。')
  await selectSceneOption(page, '设备动作', 'dim')
  await button(page, '预览变更').click()
  await settledDialog(page)
  await acknowledge(page, '/scenes/review')
  await text(page, '已发布 meeting · v2').waitFor()
  assert.deepEqual(writes.map(r => new URL(r.url()).pathname.split('/').at(-1)), ['preview', 'review', 'preview', 'apply'])
  const change = writes[0].postDataJSON()
  for (const r of writes) {
    assert.equal((await r.response())?.status(), 200)
    const data = r.postDataJSON()
    assert.ok(JSON.stringify(data.change ?? data) === JSON.stringify(change), 'review did not use the repaired draft')
  }
  const saved = (await catalog()).operations.find(v => v.ref.version === 2)
  assert.equal(saved.bindingRevision, instance.revision)
  assert.deepEqual(saved.effects, [{ ...op.effects[0], role: 'desk' }])
  assert.deepEqual(saved.inputs, op.inputs)
}
