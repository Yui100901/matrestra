import assert from 'node:assert/strict'
import { addresses, launch, withHost } from './runtime.mjs'
import { box, button, field, settledDialog, settledMenu, text } from './live.mjs'
import { lightingRoom } from './room-fixture.mjs'
import { desktop } from './scene-replay.mjs'
import { requireSelection } from './scene-preview.mjs'

async function editRole(page, index, name) {
  const control = box(page, name).nth(index)
  await control.scrollIntoViewIfNeeded()
  await control.press('Enter')
  const menu = await settledMenu(page, control, name)
  return menu.locator('.ant-select-item-option:visible')
}

export async function checkRoles({ owner: page, project, config }, url) {
  const path = url + '/console/scenes?project=' + project.id + '&scene=' + config.instance
  const row = page.getByRole('article', { name: 'meeting · v1' })
  await page.setViewportSize(desktop)
  const errors = []
  const requests = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('request', req => {
    if (/\/scenes\/(preview|review|apply|invoke)$/.test(new URL(req.url()).pathname)) requests.push(req)
  })
  // A normal catalog includes the bound template. Deliberately remove it
  // from this read only, then check that the separate disable path is intact.
  await page.route('**/api/v1/scenes/catalog', async route => {
    const response = await route.fetch({ maxRedirects: 0 })
    const catalog = await response.json()
    assert.ok(catalog.templates.length)
    await route.fulfill({ response, json: { ...catalog, templates: [] } })
  }, { times: 1 })
  await page.goto(path)
  await button(row, '编辑新版操作').click()
  await requireSelection(page, '当前实例的绑定模板不可见，请取消编辑并刷新场景。')
  assert.deepEqual(errors, [])
  await button(page, '取消').click()
  await button(row, '停用操作').click()
  const disable = await settledDialog(page)
  assert.ok(await button(disable, '预览变更').isEnabled())
  await button(disable, '取消').click()
  await disable.waitFor({ state: 'hidden' })
  // The normal catalog has two action roles. Both have already been used.
  await page.goto(path)
  await button(row, '编辑新版操作').click()
  await box(page, '动作角色').nth(1).waitFor()
  const preview = button(page, '预览变更')
  const add = button(page, '添加角色动作')
  assert.ok(await add.isDisabled())
  const choices = await editRole(page, 1, '动作角色')
  assert.equal(await choices.and(page.locator('.ant-select-item-option-disabled')).filter({ hasText: 'front · 1 台' }).count(), 1)
  await box(page, '动作角色').nth(1).press('Escape')
  await button(page, '移除动作').first().click()
  await add.click()
  await requireSelection(page, '请先选择动作角色与设备动作。')
  const choose = async (name, value) => text(await editRole(page, 1, name), value).click()
  await choose('动作角色', 'front · 1 台')
  await choose('设备动作', 'dim')
  await choose('brightness取值方式', '固定值')
  await field(page, 'brightness固定值').nth(1).fill('65')
  assert.equal(requests.length, 0)
  const [response] = await Promise.all([page.waitForResponse('**/api/v1/scenes/preview'), preview.click()])
  assert.equal(response.status(), 200)
  const data = response.request().postDataJSON()
  assert.deepEqual(data.operation.effects.map(e => e.role), ['side', 'front'])
  const dialog = await settledDialog(page)
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  // Read-only control, changing only the role. No review, apply or invocation.
  data.operation.effects[0].role = 'front'
  const rejected = await page.request.post(url + '/api/v1/scenes/preview', { data, maxRedirects: 0 })
  assert.equal(rejected.status(), 400)
  const issue = await rejected.json()
  const id = rejected.headers()['x-request-id']
  assert.ok(issue.code === 'invalid_input' && /^[A-Z2-7]{26}$/.test(id) && issue.requestId === id)
  assert.equal(requests.length, 1)
  assert.deepEqual(errors, [])
  console.log('Scene missing template, disable access, distinct flow roles and duplicate rejection passed at', desktop.width)
}

if (import.meta.main) {
  const browser = await launch()
  try {
    await withHost('dist-rooms', async (url, code, runtime) => {
      const [address] = await addresses(1)
      const fixture = await lightingRoom({ newPage: () => browser.newPage({ viewport: desktop }) },
        url, code, runtime, Number(address.split(':').at(-1)))
      // Match the grant state at the end of the tablet integration path.
      await fixture.revoke()
      await checkRoles(fixture, url)
      await Promise.all([fixture.owner.close(), fixture.visitor.close(), fixture.admin.close()])
    }, run => run('setup-code'), 'rooms', { devices: true })
  } finally { await browser.close() }
}
