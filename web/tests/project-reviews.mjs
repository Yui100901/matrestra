import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { commands } from './commerce.mjs'
import { api, assign, bootstrap, button, enable, identifier, member, noOverflow, settledDialog, text, whole } from './live.mjs'
import { launch, withHost } from './runtime.mjs'

const browser = await launch()
try {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage()
    const limited = await browser.newPage()
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'projects', 'scenes')
    const owner = await member(admin, page, url, 'manager', '研发值班人员')
    const observer = await member(admin, limited, url, 'observer', '研发值班人员')
    await assign(admin, url, owner.id, '核对项目范围', ['projects.create', 'projects.read', 'projects.manage', 'projects.link',
      'projects.inspect', 'nodes.types', 'nodes.define', 'nodes.create', 'nodes.read', 'catalog.read',
      'scenes.read', 'scenes.define', 'scenes.bind', 'iam.members', 'iam.bindings', 'iam.roles'])
    const delegation = await api(admin, url, 'iam/delegation', { memberId: owner.id, permission: 'projects.inspect', scope: whole })
    const source = await assign(admin, url, observer.id, '读取项目引用', ['projects.read', 'projects.inspect', 'projects.manage', 'projects.link', 'catalog.read'])
    const post = (path, body) => api(page, url, path, body)
    const apply = change => post('projects/apply', { change })
    const scene = change => post('scenes/apply', { change, requestId: randomUUID() })
    let project = await apply({ action: 'create', name: '核对工作区' })
    const projectId = project.id
    for (const name of ['北京研发', '杭州研发']) {
      project = await apply({ action: 'environment', name, projectId, revision: project.revision })
    }
    const detail = () => post('projects/detail', { id: projectId })
    const { environments } = await detail()
    const { template } = await scene({ action: 'template', template: { projectId, name: '统一模板', roles: [], inputs: [], outputs: [] } })
    const name = '同名场景' + '长名称'.repeat(8)
    const instances = []
    for (const env of environments) {
      const { instance } = await scene({ action: 'bind', instance: { projectId, environment: env.id,
        name, templateId: template.id, templateVersion: template.version, bindings: [] } })
      instances.push({ id: instance.id, env })
    }
    const definition = await post('nodes/types/publish', {
      definition: { name: '项目主机', kind: 'server', schema: { properties: [], events: [], actions: [] } },
    })
    const node = await post('nodes/save', { change: { action: 'create', name: '引用主机', typeId: definition.id, version: 1, endpoints: [] } })
    const save = commands(page, url, owner.password)
    await save('projects', { action: 'link', projectId, revision: project.revision, environment: environments[0].id,
      environmentRevision: environments[0].revision, target: node.id, targetRevision: node.revision, fields: ['summary'], entry: 'panel' })
    const before = await detail()
    const path = url + '/console/projects?project=' + projectId
    for (const width of [1360, 390]) {
      await page.setViewportSize({ width, height: 850 })
      await page.goto(path)
      await button(page, '预览删除').click()
      const review = await settledDialog(page)
      assert.equal(await text(review, name).count(), 2)
      for (const { id, env } of instances) {
        const row = identifier(review, id).locator('../..')
        await row.getByText('所属环境 ' + env.name, { exact: false }).waitFor()
        await identifier(row, env.id).waitFor()
      }
      await noOverflow(page)
      await button(review, '取消').click()
      await review.waitFor({ state: 'hidden' })
      await page.goto(path + '&tab=resources')
      await button(page, '反查授权').click()
      const access = await settledDialog(page)
      for (const actor of [owner, observer]) {
        const row = identifier(access, actor.id).locator('../..')
        await text(row, actor.displayName + ' · ' + actor.handle).waitFor()
        await text(row, 'projects.inspect').waitFor()
        await row.getByText('读取引用属性', { exact: false }).waitFor()
      }
      await identifier(access, source.id).first().waitFor()
      await noOverflow(page)
      await page.keyboard.press('Escape')
      await access.waitFor({ state: 'hidden' })
    }
    await page.route('**/api/v1/iam/members', route => route.abort(), { times: 1 })
    await button(page, '反查授权').click()
    const fallback = await settledDialog(page)
    await button(fallback, '重试读取名称').waitFor()
    assert.equal(await fallback.getByText('研发值班人员', { exact: false }).count(), 0)
    await identifier(fallback, observer.id).waitFor()
    await button(fallback, '重试读取名称').click()
    await text(fallback, observer.displayName + ' · ' + observer.handle).waitFor()
    await page.keyboard.press('Escape')
    await fallback.waitFor({ state: 'hidden' })
    await api(admin, url, 'iam/delegation/revoke', { id: delegation.id, revision: delegation.revision })
    await page.goto(path + '&tab=resources')
    await button(page, '反查授权').click()
    const denied = await settledDialog(page)
    await denied.getByText(/当前无法反查该引用/).waitFor()
    assert.equal(await button(denied, '复制成员编号').count(), 0)
    await limited.goto(path)
    await button(limited, '预览删除').click()
    const restricted = await settledDialog(limited)
    assert.equal(await text(restricted, name).count(), 0)
    assert.equal(await button(restricted, '复制场景编号').count(), 0)
    await button(restricted, '取消').click()
    await limited.goto(path + '&tab=resources')
    await button(limited, '预览解绑').waitFor()
    assert.equal(await button(limited, '反查授权').count(), 0)
    assert.deepEqual(await detail(), before)
    console.log('Project reviews preserve scope, distinguish duplicate scene and member names and cancel without writes')
  }, run => run('setup-code'), 'complete')
} finally {
  await browser.close()
}
