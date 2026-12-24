import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, check, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

const browser = await launch()
try {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 844 } })
    const viewer = await browser.newPage()
    const errors = []
    for (const p of [page, viewer]) {
      p.setDefaultTimeout(15000)
      p.on('pageerror', e => errors.push(e.name))
      p.on('response', r => { if (r.status() >= 400) errors.push([r.status(), new URL(r.url()).pathname]) })
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'services')
    const actor = await member(admin, page, url, 'keeper', '资源维护人')
    const reader = await member(admin, viewer, url, 'reader', '目录只读')
    await assign(admin, url, actor.id, '资料管理员', ['catalog.read', 'catalog.edit', 'catalog.define', 'catalog.export',
      'nodes.read', 'nodes.types', 'nodes.create', 'nodes.define', 'services.read', 'services.create'])
    const post = (path, input) => api(page, url, path, input)
    async function create(kind, name) {
      const type = await post('nodes/types/publish', { definition: { name: name + '类型', kind,
        schema: { properties: [], actions: [], events: [] } } })
      return post('nodes/save', { change: { action: 'create', name, typeId: type.id, version: 1, endpoints: [] } })
    }
    const lamp = await create('device', '东厅灯')
    await create('server', '机架甲')
    const policy = { name: '入口服务', owner: '东区', intervalSeconds: 30, failures: 2, enabled: false, addresses: [
      { source: 'http', label: '主地址', target: 'http://127.0.0.1:8099/health', timeoutMs: 2000, expectedStatus: 200 },
    ] }
    const { token } = await post('services/review', { policy, proof: { password: actor.password } })
    await post('services/apply', { policy, token })
    const initial = await post('catalog/search', {})
    await assign(admin, url, reader.id, '查看一盏灯', ['catalog.read'], initial.items.find(v => v.id === lamp.id).scope)
    const row = (p, name) => p.getByRole('article', { name, exact: true })
    await page.goto(url + '/console/catalog')
    await text(page, '匹配 3 项').waitFor()
    async function define(name, type, values) {
      await button(page, '管理字段和标签').click()
      const dialog = await settledDialog(page)
      await field(dialog, '字段名称').fill(name)
      if (values) await field(dialog, '新增选项').fill(values)
      else await choose(page, '字段类型', type)
      await noOverflow(page)
      await button(dialog, '保存定义').click()
      await text(page, '已保存空间字段「' + name + '」').waitFor()
      await dialog.waitFor({ state: 'hidden' })
    }
    await define('楼层', '下拉选项', '一楼\n二楼')
    await define('重点巡检', '标签')
    await check(page, '选择本页可编辑项').check()
    await button(page, '批量设置资料（3）').click()
    await settledDialog(page)
    await choose(page, '字段值', '二楼')
    await button(page, '预览资料变更').click()
    await text(page, '楼层 · 变更 3 项，保持原值 0 项').waitFor()
    await noOverflow(page)
    await apply(page, actor.password)
    await text(page, '资料已保存 · 变更 3 项').waitFor()
    for (const name of ['东厅灯', '机架甲', '入口服务']) await text(row(page, name), '楼层 · 二楼').waitFor()
    await button(row(page, '东厅灯'), '设置资料').click()
    await settledDialog(page)
    await choose(page, '管理字段', '重点巡检')
    await button(page, '预览资料变更').click()
    await button(page, '保存资料').click()
    await text(row(page, '东厅灯'), '重点巡检').waitFor()
    await noOverflow(page)
    const download = page.waitForEvent('download')
    await button(page, '导出本页 JSON').click()
    const exported = JSON.parse(readFileSync(await (await download).path(), 'utf8'))
    assert.equal(exported.filter(v => v.management.some(f => f.value === '二楼')).length, 3)
    assert.ok(!JSON.stringify(exported).includes('/health'))
    await viewer.goto(url + '/console/catalog')
    await text(viewer, '匹配 1 项').waitFor()
    await text(viewer, '重点巡检').waitFor()
    for (const name of ['管理字段和标签', '设置资料', '导出本页 JSON']) assert.equal(await button(viewer, name).count(), 0)
    assert.equal(await row(viewer, '机架甲').count(), 0)
    assert.deepEqual(errors, [])
    console.log('Shared metadata across a device, host and service, batch review, export scope and 320 px layout passed')
  }, run => run('setup-code'), 'complete')
} finally { await browser.close() }
