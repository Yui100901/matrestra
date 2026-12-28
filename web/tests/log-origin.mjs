import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { api, assign, bootstrap, box, button, enable, field, identifier, member, noOverflow, text } from './live.mjs'

export async function logOrigins(browser, graphRun, port) {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    const viewer = await browser.newPage()
    const restricted = await browser.newPage()
    page.setDefaultTimeout(12000)
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'engine', 'services', 'logs')
    const owner = await member(admin, page, url, 'logeditor')
    const reader = await member(admin, viewer, url, 'logviewer')
    const limited = await member(admin, restricted, url, 'logonly')
    const read = ['logs.read', 'services.read', 'engine.read']
    await assign(admin, url, owner.id, '维护来源', [...read, 'logs.create', 'services.create',
      'engine.create', 'engine.edit', 'engine.publish', 'engine.run'])
    await assign(admin, url, reader.id, '查看范围', read)
    await assign(admin, url, limited.id, '只登记', ['logs.read', 'logs.create'])
    const create = path => api(page, url, 'services/apply', { policy: { name: '同名入口', owner: '北区',
      intervalSeconds: 30, failures: 2, enabled: false, addresses: [{
        source: 'http', label: '检查', target: 'http://127.0.0.1:' + port + '/' + path, timeoutMs: 2000, expectedStatus: 200,
      }] } })
    const first = await create('first')
    const second = await create('second')
    const run = await graphRun(page, url, '两次执行')
    const newer = await api(page, url, 'engine/start', { id: run.graphId, version: 1,
      entry: 'start', key: 'origin-next', inputs: [] })
    const paths = []
    page.on('request', req => {
      if (req.url().includes('/api/v1/logs/')) paths.push(new URL(req.url()).pathname)
    })
    for (const [key, kind, exact, other, action, group, name] of [
      ['service', 'service', second, first, '为当前服务登记日志源', '目标服务', '同名入口'],
      ['run', 'task', run, newer, '按本次运行登记', '目标运行', '两次执行 · v1'],
    ]) {
      const address = url + '/console/logs?' + key + '=' + exact.id
      const link = key === 'service' ? '查看原服务' : '查看原运行'
      await restricted.goto(address)
      await restricted.getByText(/未找到可见(运行|服务)，请核对链接/).waitFor()
      assert.equal(await button(restricted, action).count(), 0)
      assert.equal(await text(restricted, name).count(), 0)
      await viewer.goto(address)
      await viewer.getByText(/请联系有日志源登记权限的管理员/).waitFor()
      assert.equal(await button(viewer, action).count(), 0)
      await page.goto(address + '&' + key + '=' + other.id)
      await page.getByText(/未找到可见日志源/).waitFor()
      assert.equal(await button(page, action).count(), 0)
      await page.goto(address)
      const summary = page.getByRole('group', { name: group, exact: true })
      await text(summary, name).waitFor()
      await identifier(summary, exact.id).first().waitFor()
      assert.equal(await identifier(summary, other.id).count(), 0)
      assert.ok((await summary.getByRole('link', { name: link }).getAttribute('href')).includes(exact.id))
      await button(page, action).click()
      assert.equal(await field(page, '目标标识').inputValue(), exact.id)
      assert.ok(await field(page, '目标标识').isDisabled())
      assert.ok(await box(page, '来源类型').isDisabled())
      assert.equal(await page.getByRole('switch', { name: '允许采集' }).isChecked(), false)
      await noOverflow(page)
      await button(page, '取消').click()
      assert.equal(page.url(), address)
      await button(page, action).click()
      await field(page, '来源名称').fill('仅登记' + name)
      const saved = page.waitForRequest(r => r.url().endsWith('/logs/apply'))
      await button(page, '保存日志源').click()
      const source = (await saved).postDataJSON().source
      assert.deepEqual([source.kind, source.target, source.enabled], [kind, exact.id, false])
      await page.getByText('已保存 仅登记' + name, { exact: false }).waitFor()
      await page.getByRole('link', { name: '仅登记' + name }).waitFor()
      assert.equal(page.url(), address)
      await page.reload()
      await page.getByRole('link', { name: '仅登记' + name }).waitFor()
      await page.goto(url + '/console/logs?' + key + '=' + other.id)
      await button(page, action).waitFor()
      assert.equal(await page.getByRole('link', { name: '仅登记' + name }).count(), 0)
    }
    assert.deepEqual(paths, ['/api/v1/logs/apply', '/api/v1/logs/apply'])
    await Promise.all([page, admin, restricted, viewer].map(p => p.close()))
    console.log('Exact service and run origins, disabled first sources, cancelled edits, hidden and read-only targets passed')
  }, run => run('setup-code'), 'complete', { monitorLoopback: true })
}
