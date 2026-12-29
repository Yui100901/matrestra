import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { api, assign, button, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'
import { desktop, layouts } from './scene-replay.mjs'

async function exercise(page, url, label) {
  const post = (path, data, status) => api(page, url, path, data, status)
  const project = await post('projects/apply', { change: { action: 'create', name: label } })
  await post('projects/apply', { change: { action: 'environment', projectId: project.id, revision: project.revision, name: '本地' } })
  const draft = {
    nodes: [{ id: 'start', type: 'engine.start', version: 1, sources: ['API', 'CRON'] }, { id: 'end', type: 'engine.end', version: 1 }],
    edges: [{ from: 'start', to: 'end' }],
  }
  const graph = await post('engine/save', { name: label, draft })
  const { plan } = await post('engine/preview', { name: label, draft, id: graph.id, revision: graph.revision })
  await post('engine/publish', { id: graph.id, revision: graph.revision, digest: plan.digest })

  const writes = [], extra = []
  const observe = req => {
    const path = new URL(req.url()).pathname
    if (!path.startsWith('/api/v1/')) return
    if (/\/(login|authenticator|confirmations|review|preview|invoke)(\/|$)/.test(path) ||
      /"(proof|password|code|token)"\s*:/.test(req.postData() ?? '')) extra.push(path)
    if (path.endsWith('/apply')) writes.push(req.postDataJSON().change.action)
  }
  const save = async (title, route) => {
    const [res] = await Promise.all([
      page.waitForResponse('**/api/v1/' + route + '/apply'),
      button(page, title).evaluate(b => { b.click(); b.click() }),
    ])
    assert.equal(res.status(), 200)
    const body = res.request().postDataJSON()
    assert.ok(body.requestId)
    return body
  }
  page.on('request', observe)
  await page.goto(url + '/console/scenes?project=' + project.id)
  await button(page, '新建模板').click()
  await field(page.getByRole('region', { name: '场景配置' }), '模板名称').fill(label)
  const template = await save('保存', 'scenes')
  await text(page, '已保存模板 v1').waitFor()
  await button(page, '新建实例').click()
  await field(page.getByRole('region', { name: '场景配置' }), '实例名称').fill(label)
  const binding = await save('保存', 'scenes')
  await text(page, '已保存绑定修订 1').waitFor()
  await noOverflow(page)
  await page.goto(url + '/console/engine?graph=' + graph.id)
  const more = button(page, '更多工具')
  await more.or(button(page, '运行与规则')).first().waitFor()
  if (await button(page, '运行与规则').isVisible()) await button(page, '运行与规则').click()
  else {
    await more.click()
    await page.getByRole('menuitem', { name: '运行与规则', exact: true }).click()
  }
  await settledDialog(page)
  await page.getByRole('tab', { name: '触发规则' }).click()
  await button(page, '新建规则').click()
  await choose(page, '入口与来源', 'start · 定时')
  const rule = await save('保存规则', 'engine/rules')
  await button(page, '启用规则').waitFor()
  await noOverflow(page)
  page.off('request', observe)
  assert.deepEqual(extra, [])
  assert.deepEqual(writes, ['template', 'bind', 'publish'])

  // Simulate a lost response to each creation. Replaying a creation ID
  // cannot turn it into an edit, another instance or a live schedule.
  await post('scenes/apply', template, 409)
  await post('scenes/apply', binding, 409)
  await post('engine/rules/apply', rule, 409)
  const cat = await post('scenes/catalog', { id: project.id })
  assert.deepEqual([cat.templates.length, cat.instances.length, cat.operations.length], [1, 1, 0])
  const rules = await post('engine/rules', { id: graph.id })
  assert.equal(rules.rules.length, 1)
  assert.equal(rules.rules[0].enabled, false)
  assert.equal(rules.rules[0].nextAt, 0)
  assert.deepEqual(rules.history, [])
  assert.deepEqual(await post('engine/history', { id: graph.id }), [])
  return { template, rule }
}

export async function definitionSaves(browser) {
  await withHost('dist-flows', async (url, _, runtime) => {
    const root = await browser.newPage({ viewport: desktop })
    const editor = await browser.newPage({ viewport: layouts[1] ?? desktop })
    const errors = []
    for (const page of [root, editor]) {
      page.on('pageerror', e => errors.push(e.name))
      page.setDefaultTimeout(15000)
    }
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(root, url, 'login', { space: 'default', handle: 'root', password })
    await api(root, url, 'me/password/skip', {})
    await enable(root, url, 'catalog', 'projects', 'engine', 'scenes')
    const author = await member(root, editor, url, 'designer', '设计员', 'default')
    const grant = await assign(root, url, author.id, '定义维护', [
      'projects.create', 'projects.read', 'projects.manage', 'scenes.read', 'scenes.define', 'scenes.bind',
      'engine.read', 'engine.edit', 'engine.create', 'engine.publish', 'engine.run', 'engine.rules',
    ])
    let stale
    for (const [page, pass, role] of [[editor, author.password, '授权成员'], [root, password, '安装管理员']]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === root)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await exercise(page, url, role)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: pass })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      const latest = await exercise(page, url, role + '已绑定')
      if (page === editor) stale = latest
    }
    await api(root, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await api(editor, url, 'scenes/apply', stale.template, 403)
    await api(editor, url, 'engine/rules/apply', stale.rule, 403)
    assert.deepEqual(errors, [])
    await editor.close()
    await root.close()
    console.log('Template, binding and disabled rule direct saves for member and installation root, with and without MFA, passed')
  }, undefined, 'flows')
}
