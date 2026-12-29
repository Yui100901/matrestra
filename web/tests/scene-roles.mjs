import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, box, button, enable, field, member, noOverflow, text } from './live.mjs'
import { selectSceneOption } from './scene-preview.mjs'
import { desktop, layouts } from './scene-replay.mjs'
import { sensorSchema } from './sensor-fixture.mjs'

const browser = await launch()
try {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: layouts[1] ?? desktop })
    const types = '/api/v1/nodes/types'
    const requests = [], saves = [], errors = [], unexpected = []
    page.setDefaultTimeout(12000)
    page.on('pageerror', e => errors.push(e.name))
    page.on('request', r => {
      const path = new URL(r.url()).pathname
      if (path.startsWith(types)) requests.push(path)
      if (path.endsWith('/scenes/apply')) saves.push(r.postDataJSON().change.template)
      if (/\/(scenes\/(preview|review)|me\/authenticator)$/.test(path)) unexpected.push(path)
    })
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'engine', 'projects', 'scenes')
    const user = await member(admin, page, url, 'editor', '场景设计员')
    await assign(admin, url, user.id, '场景设计', ['projects.read','projects.create','projects.manage','scenes.read','scenes.define'])
    const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '办公区' } })
    const path = url + '/console/scenes?project=' + project.id
    const click = name => button(page, name).click()
    const submit = button(page, '保存')
    async function open(edit = false, location = path) {
      await page.goto(location)
      if (edit) await page.getByRole('link', { name: '模板详情', exact: true }).click()
      await click(edit ? '编辑新版模板' : '新建模板')
      await page.getByRole('region', { name: '场景配置' }).waitFor()
      await noOverflow(page)
    }
    async function pure(readable) {
      const other = await api(page, url, 'projects/apply', { change: { action: 'create', name: '计算' + saves.length } })
      await open(false, url + '/console/scenes?project=' + other.id)
      await field(page, '模板名称').fill('计算')
      assert.deepEqual(requests, [], 'a template without device roles must not fetch node types')
      assert.equal(await button(page, '添加设备角色').count(), readable ? 1 : 0)
      await submit.click()
      await text(page, '已保存模板 v1').waitFor()
      assert.deepEqual(saves.at(-1).roles, [])
      assert.deepEqual(requests, [])
      await page.goto('about:blank')
    }

    await pure(false)
    await enable(admin, url, 'nodes')
    await pure(false)
    // Keep the real denial for a late response after a previously valid read.
    const denied = await page.request.get(url + types)
    assert.equal(denied.status(), 403)
    const access = await assign(admin, url, user.id, '发布设备类型', ['nodes.types', 'nodes.define'])
    await pure(true)
    await open()
    await field(page, '模板名称').fill('会议室')
    await click('添加设备角色')
    await text(page, '还没有已发布的设备类型。请先在节点管理中发布设备类型。').waitFor()
    assert.ok(await submit.isDisabled())
    assert.deepEqual(requests, [types])
    const def = await api(page, url, 'nodes/types/publish', { definition: { name: '会议灯', kind: 'device', schema: sensorSchema } })
    await click('重新读取类型')
    await field(page, '角色1标识').fill('lamp')
    await selectSceneOption(page, '角色1类型', '会议灯 · v1')
    await selectSceneOption(page, '角色1能力', '属性 · brightness')
    await submit.click()
    await text(page, '已保存模板 v1').waitFor()
    const roles = saves.at(-1).roles
    assert.deepEqual(roles, [{ key: 'lamp', count: 1, typeId: def.id, capability: 1, fields: ['property.brightness'] }])

    // A newer type must not replace the capability recorded in the template.
    await api(page, url, 'nodes/types/publish', { definition: { ...def, name: '新版会议灯' } })
    await page.route(url + types, r => r.abort(), { times: 1 })
    await open(true)
    await page.getByText(/连接失败/).waitFor()
    assert.ok(await submit.isDisabled())
    await field(page, '模板名称').fill('保留输入')
    await page.route(url + types, r => r.fulfill({ response: denied }), { times: 1 })
    await click('重新读取类型')
    await page.getByText(/已失去查看节点类型的权限/).waitFor()
    assert.ok(await submit.isDisabled())
    assert.equal(await button(page, '移除角色1').count(), 0)
    await click('重新读取类型')
    await text(page, '会议灯 · v1').first().waitFor()
    assert.equal(await field(page, '模板名称').inputValue(), '保留输入')
    await submit.click()
    await text(page, '已保存模板 v2').waitFor()
    assert.deepEqual(saves.at(-1).roles, roles)
    assert.ok(requests.includes(types + '/version'))
    await page.goto('about:blank')

    await api(admin, url, 'iam/bindings/revoke', { id: access.id, revision: access.revision })
    await api(page, url, 'nodes/types', undefined, 403)
    requests.length = 0
    await page.setViewportSize(layouts[0])
    await open(true)
    await page.getByText(/查看节点类型.*nodes.types/).waitFor()
    await page.getByText(/lamp × 1 .*v1.*property.brightness/).waitFor()
    await noOverflow(page)
    assert.equal(await button(page, '添加设备角色').count(), 0)
    assert.equal(await box(page, '角色1类型').count(), 0)
    assert.ok(await submit.isDisabled())
    assert.deepEqual(requests, [])
    assert.deepEqual(errors, [])
    assert.deepEqual(unexpected, [])
    console.log('Complete scene roles passed with disabled, restricted, empty, published, failed, denied and pinned types')
  }, run => run('setup-code'), 'complete')
} finally {
  await browser.close()
}
