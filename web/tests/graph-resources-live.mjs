// Invoked by TestReleaseConsole/graph_resources on a loopback fixture.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { addition, delay } from '../src/features/engine/model.ts'
import { fragment } from '../src/features/delivery/templates.ts'
import { launch } from './runtime.mjs'
import { acknowledge, api, box, button, field, noOverflow, settledMenu } from './live.mjs'

const { TEST_GRAPH_URL: url, TEST_GRAPH_LOGIN: password, TEST_GRAPH_PROJECT: project } = process.env
assert.ok(new URL(url).hostname === '127.0.0.1' && password && project)
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  page.setDefaultTimeout(15000)
  const errors = []
  const writes = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('request', r => {
    const path = new URL(r.url()).pathname
    if (/\/(?:engine\/(?:save|publish|start|restore)|delivery\/(?:services\/apply|repositories\/(?:apply|lock)))$/.test(path))
      writes.push(path.split('/').at(-1))
  })

  async function submit(name, path) {
    const [res] = await Promise.all([
      page.waitForResponse(r => new URL(r.url()).pathname.endsWith(path) && r.request().method() === 'POST'),
      button(page, name).click(),
    ])
    assert.equal(res.status(), 200, name)
    return res.json()
  }
  async function service(name) {
    await button(page, '添加项目服务').click()
    await field(page, '服务名称').fill(name)
    assert.equal(await field(page, '服务标识').inputValue(), name.toLowerCase().replace(' ', '_'))
    assert.equal(await field(page, '服务说明').count(), 0)
    assert.equal(await button(page, '保存并选用实例').isDisabled(), true)
    const host = box(page, '首个部署服务器')
    await host.scrollIntoViewIfNeeded()
    await host.press('Enter')
    const choices = await settledMenu(page, host, '首个部署服务器')
    await choices.locator('.ant-select-item-option:visible').filter({ hasText: '测试主机' }).click()
    await page.getByRole('region', { name: '部署位置' }).waitFor()
    const receipt = await submit('保存并选用实例', '/delivery/services/apply')
    assert.ok(receipt.firstTargetId && receipt.projectId === project)
    await button(page, '添加项目服务').waitFor()
    return receipt.firstTargetId + '@1'
  }
  async function repository(index, alias) {
    await field(page, '仓库' + index + '别名').fill(alias)
    await field(page, '仓库' + index + '目录').fill('src/' + alias)
    await button(page, '保存仓库').click()
    if (index > 1) await acknowledge(page, '/delivery/repositories/review', { name: '确认仓库变更' })
    await button(page, '拉取并选用提交').waitFor()
    assert.equal(writes.filter(v => v === 'lock').length, index - 1)
    const lock = await submit('拉取并选用提交', '/delivery/repositories/lock')
    assert.equal(lock.pins.length, index)
    return lock.id
  }

  await api(page, url, 'login', { space: 'east', handle: 'integrator', password })
  const link = url + '/console/projects?project=' + project + '&tab=delivery&panel=chains'
  await page.goto(link)
  await page.getByRole('button', { name: /新建执行链$/ }).click()
  await page.getByRole('group', { name: '执行链预设' }).getByText('构建并部署', { exact: true }).click()
  await field(page, '执行链名称').fill('Order API')
  await button(page, '添加项目服务').click()
  await field(page, '服务名称').fill('unsaved')
  await button(page, '取消').click()
  assert.equal(await field(page, '执行链名称').inputValue(), 'Order API')
  assert.deepEqual(writes, [])
  const first = await service('Api Alpha')
  await button(page, '添加项目仓库').click()
  const lock = await repository(1, 'api')
  await box(page, '选择仓库提交 repository').waitFor()
  assert.equal(await field(page, '执行链名称').inputValue(), 'Order API')
  await noOverflow(page)
  const graph = await submit('创建并编辑执行链', '/engine/save')
  const read = () => api(page, url, 'engine/detail', { id: graph.id, version: 0 })
  const extract = draft => ({
    lock: draft.nodes.find(n => n.id === 'start').parameters.find(p => p.name === 'repository').default,
    target: draft.nodes.find(n => n.id === 'deploy').inputs.find(i => i.name === 'target').value,
  })
  assert.deepEqual(extract((await read()).draft), { lock, target: first })

  await button(page, '节点 build').click()
  await field(page, '节点显示名').fill('本地构建')
  await button(page, '缩小画布').click()
  const zoom = page.getByRole('group', { name: '画布缩放' })
  const ratio = await zoom.innerText()
  await button(page, '添加项目仓库并设置默认提交').click()
  assert.equal(await field(page, '仓库1目录').count(), 0)
  const secondLock = await repository(2, 'web')
  assert.equal(await field(page, '节点显示名').inputValue(), '本地构建')
  assert.equal(await zoom.innerText(), ratio)
  await button(page, '节点 deploy').click()
  const second = await service('Api Beta')
  assert.equal(await zoom.innerText(), ratio)
  await submit('保存草稿', '/engine/save')
  await page.getByText('草稿已保存 · 修订 2').waitFor()
  const current = await read()
  assert.equal(current.latest, 0)
  assert.deepEqual(extract(current.draft), { lock: secondLock, target: second })
  const build = current.draft.nodes.find(n => n.id === 'build')
  assert.equal(build.label, '本地构建')
  assert.equal(build.inputs.find(i => i.name === 'repository').from, 'start')
  assert.deepEqual(writes, ['apply', 'apply', 'lock', 'save', 'apply', 'lock', 'apply', 'save'])
  await noOverflow(page)
  assert.deepEqual(errors, [])
  console.log('inline repository + service: preserved chain, grants, canvas, and entry link')

  // Prepare two harmless local versions. Direct fixture calls are separate
  // from page requests, so any unexpected publish or start is detectable.
  const engine = (op, data) => api(page, url, 'engine/' + op, data)
  async function publish(draft, name, base) {
    draft.nodes[0].sources = ['MANUAL']
    const { id, revision } = await engine('save', { name, draft, ...base })
    const { plan } = await engine('preview', { name, draft, id, revision })
    await engine('publish', { id, revision, digest: plan.digest })
    return { id, revision }
  }
  const initial = await publish(addition(), '历史链', { id: '', revision: 0, projectId: project, requestId: randomUUID() })
  const live = await publish(delay(), '当前链', initial)
  const release = await engine('version', { id: live.id, version: 1 })
  writes.length = 0
  await page.goto(link)
  await button(page, '版本历史').click()
  await button(page, '比较与恢复 v1').click()
  await button(page, '恢复 v1 到草稿').click()
  await page.getByText(/不会发布、运行或更改触发规则/).waitFor()
  await button(page, '取消恢复').click()
  assert.deepEqual(writes, [])
  await engine('save', { ...live, name: '其他编辑者', draft: delay() })
  await button(page, '恢复 v1 到草稿').click()
  await page.getByText(/权限已变化，请刷新后重新比较/).waitFor()
  assert.ok(await button(page, '确认恢复到草稿').isDisabled())
  await button(page, '刷新并重新比较').click()
  await button(page, '恢复 v1 到草稿').click()
  await page.getByText(/当前草稿修订 3/).waitFor()
  const result = await submit('确认恢复到草稿', '/engine/restore')
  assert.equal(result.revision, 4)
  await page.getByText(/已将 v1 恢复到草稿修订 4/).waitFor()
  await button(page, '打开当前草稿').click()
  await button(page, '节点 plus').waitFor()
  assert.equal(await field(page, '执行图名称').inputValue(), '其他编辑者')
  const restored = await engine('detail', { id: live.id, version: 0 })
  assert.equal(restored.latest, 2)
  assert.equal(restored.replaced.revision, 3)
  assert.deepEqual(restored.draft, release.plan.draft)
  assert.deepEqual(writes, ['restore'])
  await noOverflow(page)
  assert.deepEqual(errors, [])
  console.log('published version restore: explicit comparison and recheck, no new publication or run')

  const draft = fragment({ recipe: 'HISTORY_DEPLOY', target: first, repository: false, profile: '', product: '' })
  draft.nodes[0].parameters[0].product = { kind: 'file', name: 'app', path: 'app' }
  await publish(draft, '历史版本上线', { id: '', revision: 0, projectId: project, requestId: randomUUID() })
  writes.length = 0
  await page.goto(link.replace('panel=chains', 'panel=outputs'))
  await field(page, '产物名称').fill('does-not-exist')
  await button(page, '应用筛选').click()
  await page.getByText('没有符合筛选条件的版本。').waitFor()
  await field(page, '产物名称').fill('app')
  await field(page, '提交 SHA').fill('nope')
  assert.ok(await button(page, '应用筛选').isDisabled())
  await field(page, '提交 SHA').fill('')
  await button(page, '应用筛选').click()
  await button(page, '选择执行链').click()
  const picker = box(page, '匹配的执行链入口')
  await picker.scrollIntoViewIfNeeded()
  await picker.press('Enter')
  const options = await settledMenu(page, picker, '匹配的执行链入口')
  await options.locator('.ant-select-item-option:visible').filter({ hasText: '历史版本上线' }).click()
  await button(page, '核验原件并填写参数').click()
  await page.getByText(/已锁定原件/).waitFor()
  assert.ok(await box(page, '手动入口').isDisabled())
  await button(page, '手动启动').click()
  const review = page.getByRole('dialog', { name: '核对手动运行' })
  await review.getByText(/已核验原件/).waitFor()
  assert.ok((await review.innerText()).includes(process.env.TEST_GRAPH_ARTIFACT))
  assert.ok((await review.innerText()).includes('Api Alpha'))
  await button(review, '取消').click()
  await button(page, '关闭面板').click()
  assert.equal(await field(page, '产物名称').inputValue(), 'app')
  assert.deepEqual(writes, [])
  await noOverflow(page)
  assert.deepEqual(errors, [])
  console.log('artifact catalog: filtered, pinned a published entry, verified the deployment destination, cancelled without running')
} finally {
  await browser.close()
}
