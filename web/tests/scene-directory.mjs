import assert from 'node:assert/strict'
import { api, assign, box, button, field, member, noOverflow, settledDialog, text, verify } from './live.mjs'
import { commands } from './commerce.mjs'
import { selectSceneOption } from './scene-preview.mjs'
import { sizes } from './scene-replay.mjs'

const link = (p, name) => p.getByRole('link', { name, exact: true })
const catalog = (page, url, id) => api(page, url, 'scenes/catalog', { id })

// The timed replay uses neither these extra data nor these extra requests.
export async function cancelBinding(source, url) {
  const page = await source.context().newPage()
  await page.setViewportSize(sizes[0])
  const { searchParams } = new URL(source.url())
  const project = searchParams.get('project')
  const before = await catalog(page, url, project)
  const requests = []
  page.on('request', r => { if (/\/scenes\/(review|apply)$/.test(r.url())) requests.push(r.url()) })
  await page.goto(url + '/console/scenes?project=' + project)
  await field(page, '搜索场景').fill('一号灯')
  await link(page, '场景详情').click()
  await button(page, '编辑绑定').click()
  await box(page, '绑定 lamp').press('Backspace')
  await selectSceneOption(page, '绑定 lamp', '二号灯 · panel')
  await button(page, '预览变更').click()
  const preview = await settledDialog(page)
  await preview.getByText(/移除 · lamp · 一号灯/).waitFor()
  await preview.getByText(/新增 · lamp · 二号灯/).waitFor()
  await button(preview, '取消').click()
  await preview.waitFor({ state: 'hidden' })
  await button(page, '取消').click()
  await button(page, '放弃并离开').click()
  await button(page, '调用操作').waitFor()
  await page.goBack()
  const row = page.getByRole('article', { name: '甲室', exact: true })
  await row.getByText(/一号灯/).waitFor()
  assert.equal(await field(page, '搜索场景').inputValue(), '一号灯')
  assert.deepEqual(await catalog(page, url, project), before)
  assert.deepEqual(requests, [])
  await page.close()
}

export async function sceneDirectory(browser, admin, source, url, owner) {
  const page = await source.context().newPage()
  page.setDefaultTimeout(12000)
  const { searchParams } = new URL(source.url())
  const project = searchParams.get('project')
  const directory = url + '/console/scenes?project=' + project
  const { templates: [template], instances: [v] } = await catalog(page, url, project)
  const detail = directory + '&scene=' + v.id
  const save = commands(page, url, owner.password)
  const errors = [], reads = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('request', r => {
    if (/\/scenes\/(get|history)$/.test(r.url())) reads.push(r.url())
  })

  // A real concurrent version invalidates the review. The original nonsecret
  // name stays editable, and the previous operation remains bound to v1.
  await page.goto(directory + '&template=' + template.id)
  await button(page, '编辑新版模板').click()
  await field(page, '模板名称').fill('本地未保存')
  await button(page, '预览变更').click()
  const dialog = await verify(page, owner.password)
  await save('scenes', { action: 'template', template: { ...template, name: '新版会议室' } })
  const [conflict] = await Promise.all([
    page.waitForResponse('**/api/v1/scenes/apply'), button(dialog, '确认执行').click(),
  ])
  assert.equal(conflict.status(), 409)
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(await field(page, '模板名称').inputValue(), '本地未保存')
  await button(page, '取消').click()
  await button(page, '放弃并离开').click()
  await text(page, '模板详情').waitFor()

  for (let i = 1; i <= 13; i++) {
    await save('scenes', { action: 'bind', instance: { ...v, id: '', revision: 0, name: '分会场 ' + i } })
  }
  const { instances } = await catalog(page, url, project)
  const last = instances.filter(item => item.name.startsWith('分会场')).at(-1)
  const row = page.locator('[data-list-row="' + last.id + '"]')
  for (const viewport of sizes) {
    await page.setViewportSize(viewport)
    reads.length = 0
    await page.goto(directory)
    await text(page, '场景实例 · 14').waitFor()
    assert.equal(await button(page, '编辑绑定').count(), 0)
    assert.deepEqual(reads, [])
    await field(page, '搜索场景').fill('分会场')
    await page.locator('.ant-pagination-item-2').click()
    await link(row, '场景详情').click()
    await button(page, '编辑绑定').waitFor()
    assert.equal(new URL(page.url()).searchParams.get('scene'), last.id)
    await noOverflow(page)
    await page.goBack()
    await row.waitFor()
    assert.equal(await field(page, '搜索场景').inputValue(), '分会场')
    assert.ok(await row.evaluate(e => document.activeElement === e))
    await button(page, '场景模板 · 1').click()
    await text(page, '新版会议室 · v2').waitFor()
    await link(page, '模板详情').click()
    await link(page, '查看 v1').click()
    await text(page, '当前 v1').waitFor()
    assert.equal(await button(page, '编辑新版模板').count(), 0)
    await button(page, '新建实例').click()
    await text(page, '会议室 · v1').first().waitFor()
    await noOverflow(page)
    await button(page, '取消').click()
    await text(page, '当前 v1').waitFor()
    await page.goto(detail + '&view=history')
    await link(page, '调用详情').click()
    await text(page, '固定流程 v1 · 入口 start').waitFor()
    const run = new URL(await link(page, '查看流程运行').getAttribute('href'), page.url())
    assert.equal(run.searchParams.get('version'), '1')
    assert.ok(run.searchParams.get('run'))
    await noOverflow(page)
    await page.reload()
    await text(page, '固定流程 v1 · 入口 start').waitFor()
  }
  await page.goto(directory + '&template=' + template.id + '&version=1&version=2')
  await text(page, '场景链接不明确，请重新选择实例。').waitFor()
  assert.equal(await button(page, '新建实例').count(), 0)
  await page.goto(directory + '&scene=' + last.id + '&invocation=' + searchParams.get('invocation'))
  await text(page, '该调用与当前场景不匹配。').waitFor()
  assert.equal(await link(page, '查看流程运行').count(), 0)
  assert.deepEqual(errors, [])

  const user = await browser.newPage({ viewport: sizes[0] })
  const reader = await member(admin, user, url, 'sceneviewer', '场景查看员')
  await assign(admin, url, reader.id, '项目查看', ['projects.read'])
  const scope = { project, environment: v.environment, node: v.id, object: v.id }
  await assign(admin, url, reader.id, '单个场景', ['scenes.read'], scope)
  for (const run of [false, true]) {
    if (run) await assign(admin, url, reader.id, '仅运行', ['scenes.read', 'scenes.run'], scope)
    await user.goto(detail)
    await text(user, '项目操作').waitFor()
    for (const name of ['编辑绑定', '停用实例', '新建操作', '编辑新版操作', '停用操作']) {
      assert.equal(await button(user, name).count(), 0)
    }
    assert.equal(await button(user, '调用操作').count(), Number(run))
    if (run) {
      await button(user, '调用操作').click()
      const modal = await settledDialog(user)
      await noOverflow(user)
      await button(modal, '取消').click()
    }
    await user.goto(directory + '&create=template')
    await text(user, '当前场景不可用，请重新选择实例。').waitFor()
    assert.equal(await field(user, '模板名称').count(), 0)
  }
  await user.goto(directory + '&scene=' + last.id)
  await text(user, '当前场景不可用，请重新选择实例。').waitFor()
  await Promise.all([page.close(), user.close()])
  console.log('Scene list, previous template, lost update, pinned history and per-instance roles passed at 320/390/1440')
}
