import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, field, member, noOverflow, text } from './live.mjs'
import { eventually, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

export async function deviceJourney(browser, tag) {
  await withHost('dist-' + tag, async (url, code, runtime) => {
    const admin = await browser.newPage(), page = await browser.newPage(), viewer = await browser.newPage()
    const errors = []
    for (const tab of [page, viewer]) {
      tab.on('pageerror', err => errors.push(err.name))
      tab.setDefaultTimeout(15000)
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules, 'actions')
    const owner = await member(admin, page, url, 'registrar', '设备管理员')
    const reader = await member(admin, viewer, url, 'limited', '仅读数')
    await assign(admin, url, owner.id, '设备操作', [...registrarPoints, 'telemetry.read', 'telemetry.history',
      'events.read', 'events.subscribe', 'actions.read', 'actions.run'])
    const type = await api(page, url, 'nodes/types/publish', { definition: { name: '监测灯', kind: 'device',
      schema: { ...sensorSchema, actions: [{ key: 'dim', risk: 'normal', access: 'free', inputs: [], outputs: [] }] } } })
    const { node, report } = await sensor(page, owner.password, runtime, url, type, '休息区主灯')
    const other = await api(page, url, 'nodes/save', { change: { action: 'create', name: '其他区域灯', typeId: type.id, version: 1, endpoints: [] } })
    const scope = { project: 'inventory', environment: 'device', node: node.id, object: node.id }
    const grant = await assign(admin, url, reader.id, '仅读取主灯', ['telemetry.read'], scope)
    await report('humidity', 50)
    const overview = url + '/console/device-overview'
    const visible = await eventually(() => api(viewer, url, 'devices/overview', { filter: 'abnormal' }),
      p => p.matched === 1, 'humidity sample should expire')
    assert.equal(visible.devices, 1)
    assert.ok(visible.items[0].lastReportedAt)
    for (const name of ['state', 'connection', 'canReadActions', 'selectionRevision', 'canReadNode']) {
      assert.ok(!(name in visible.items[0]), name)
    }
    const reads = []
    viewer.on('request', req => {
      if (/api\/v1\/(devices|actions|nodes)\//.test(req.url())) reads.push(new URL(req.url()).pathname)
    })
    await viewer.goto(overview)
    const link = (scope, name) => scope.getByRole('link', { name, exact: true })
    await link(viewer, node.name).click()
    assert.equal(await link(viewer, '核对设备角色').count(), 0)
    await link(viewer, '观测与历史').click()
    await button(viewer, '实际与期望').waitFor()
    assert.equal(await link(viewer, '接入资料').count(), 0)
    assert.equal(await link(viewer, '动作与回执').count(), 0)
    assert.equal(await text(viewer, other.name).count(), 0)
    assert.ok(reads.length && reads.every(path => path.endsWith('/devices/overview')))
    await api(viewer, url, 'devices', undefined, 403)
    await api(viewer, url, 'actions/nodes', undefined, 403)
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await text(viewer, '没有访问权限').waitFor()
    assert.equal(await viewer.locator('main').getByText(node.name).count(), 0)
    const writes = []
    page.on('request', req => { if (/(apply|save|preview|follow)$/.test(req.url())) writes.push(new URL(req.url()).pathname) })
    for (const width of [320, 390, 1440]) {
      await page.setViewportSize({ width, height: 860 })
      await page.goto(overview)
      await text(page, '符合条件 2 台').waitFor()
      await link(page, '新增接入').waitFor()
      await page.getByRole('button', { name: /异常设备/ }).click()
      await text(page, '符合条件 1 台').waitFor()
      const search = field(page, '查找设备')
      await search.fill('主灯')
      const query = page.waitForResponse('**/api/v1/devices/overview')
      await search.press('Enter')
      assert.equal((await query).request().postDataJSON().keyword, '主灯')
      const row = page.locator('[data-list-row="' + node.id + '"]')
      await row.locator('time').waitFor()
      await noOverflow(page)
      await link(row, node.name).click()
      const nav = page.getByRole('navigation', { name: '设备详情导航' })
      for (const [label, path, ready] of [
        ['接入资料', 'devices', button(page, '刷新状态')],
        ['观测与历史', 'telemetry', button(page, '实际与期望')],
        ['动作与回执', 'actions', button(page, '预检单台动作')],
        ['告警与订阅', 'telemetry', button(page, '订阅此字段')],
      ]) {
        await link(nav, label).click()
        await ready.waitFor()
        await nav.waitFor()
        const current = new URL(page.url())
        assert.equal(current.pathname, '/console/' + path)
        assert.equal(current.searchParams.get('node'), node.id)
        await noOverflow(page)
      }
      await button(page, '返回设备总览').click()
      await row.waitFor()
      assert.equal(await search.inputValue(), '主灯')
      assert.equal(await page.getByRole('button', { name: /异常设备/ }).getAttribute('aria-pressed'), 'true')
      assert.ok(await row.evaluate(el => el === document.activeElement))
    }
    await page.goto(overview + '?node=' + node.id + '&node=' + other.id)
    await page.getByText(/设备链接不明确/).waitFor()
    assert.equal(await link(page, '单台动作').count(), 0)
    assert.deepEqual(writes, [])
    await assign(admin, url, owner.id, '仅读本人试算', ['iam.effective_read'])
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto(overview + '?node=' + node.id)
    const inspect = link(page, '核对设备角色')
    await inspect.click()
    const target = new URL(page.url()).searchParams
    assert.equal(target.get('target'), node.id)
    assert.equal(target.get('module'), 'identity')
    const base = url + '/console/effective?module='
    const submit = button(page, '试算权限')
    for (const module of ['identity', 'telemetry']) {
      if (module === 'telemetry') await page.goto(base + module + '&node=' + node.id)
      const response = page.waitForResponse('**/iam/effective-permissions/preview')
      await submit.click()
      const preview = await response
      assert.equal(preview.status(), 200)
      assert.deepEqual(preview.request().postDataJSON(), { memberId: owner.id, target: { module, id: node.id } })
      await field(page, '筛选有效权限').waitFor()
      await noOverflow(page)
    }
    for (const query of ['identity&node=' + node.id + '&node=' + other.id,
      'telemetry&node=' + node.id + '&target=' + other.id, 'nodes&node=' + node.id]) {
      await page.goto(base + query)
      await text(page, '原资源不可用，请重新选择').waitFor()
      assert.ok(await submit.isDisabled())
    }
    await button(page, '清除资源').click()
    await page.waitForURL(url + '/console/effective')
    assert.deepEqual(errors, [])
    await page.close()
    await viewer.close()
    await admin.close()
    console.log('Device journey, scoped last report, list focus and 320/390/1440 passed')
  }, run => run('setup-code'), tag, { devices: true })
}
