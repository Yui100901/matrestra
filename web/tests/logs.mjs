import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, enable, field, member, noOverflow, text } from './live.mjs'

const browser = await launch()
const server = createServer((_, response) => { response.writeHead(200); response.end('secret body') })
server.listen(0, '127.0.0.1')
await once(server, 'listening')
try {
  await withHost('dist-logs', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 800 } })
    const other = await browser.newPage()
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'services', 'logs')
    const owner = await member(admin, page, url, 'collector', '采集员')
    const reader = await member(admin, other, url, 'reader', '值班员')
    await assign(admin, url, owner.id, '来源维护', ['logs.read', 'logs.create', 'logs.collect', 'logs.manage', 'logs.filter', 'logs.export', 'services.read', 'services.probe', 'services.create'])
    await assign(admin, url, reader.id, '来源只读', ['logs.read', 'services.read'])
    const policy = { name: '入口', owner: '东区', intervalSeconds: 30, failures: 2, enabled: false, addresses: [
      { source: 'http', label: '东区', target: 'http://127.0.0.1:' + server.address().port + '/health', timeoutMs: 2000, expectedStatus: 200 },
    ] }
    const { token } = await api(page, url, 'services/review', { policy, proof: { password: owner.password } })
    const saved = await api(page, url, 'services/apply', { policy, token })
    const probe = () => api(page, url, 'services/probe', { id: saved.id, revision: saved.revision })
    await probe()
    await other.goto(url + '/console/logs')
    await text(other, '请联系管理员分配日志读取范围，登记来源还需要日志源登记权限。').waitFor()
    assert.equal(await button(other, '登记日志源').count(), 0)
    await page.goto(url + '/console/logs')
    await button(page, '设置第一个来源').click()
    await field(page, '来源名称').fill('观察入口')
    await field(page, '目标标识').fill(saved.id)
    await button(page, '复核采集').click()
    await apply(page, owner.password)
    await button(page, '查看日志').click()
    const records = page.getByRole('region', { name: '脱敏记录' })
    await records.getByText(/status=200/).waitFor()
    await noOverflow(page)
    await button(page, '暂停跟随').click()
    await probe()
    await page.waitForResponse(r => r.url().endsWith('/logs/renew'))
    assert.equal(await records.getByText(/status=200/).count(), 1)
    await page.route('**/logs/poll', route => route.abort(), { times: 1 })
    await button(page, '跟随日志').click()
    await page.getByText(/正在从上次位置重连/).waitFor()
    await records.getByText(/status=200/).nth(1).waitFor()
    await field(page, '筛选日志').fill('good')
    await button(page, '重新订阅').click()
    await records.getByText(/status=200/).nth(1).waitFor()
    const [file] = await Promise.all([page.waitForEvent('download'), button(page, '导出窗口').click()])
    const data = readFileSync(await file.path(), 'utf8')
    assert.equal(data.split('\n').length, 2)
    assert.ok(data.includes('status=200') && !data.includes('secret body') && !data.includes('/health'))
    await other.goto(url + '/console/logs')
    await button(other, '查看日志').click()
    await other.getByText(/status=200/).first().waitFor()
    assert.equal(await button(other, '导出窗口').count(), 0)
    assert.equal(await field(other, '筛选日志').count(), 0)
    await Promise.all([other.waitForResponse(r => r.url().endsWith('/logs/close')), button(other, '关闭查看').click()])
    await button(page, '设置').click()
    await page.getByRole('switch', { name: '允许采集' }).click()
    await button(page, '复核采集').click()
    await apply(page, owner.password)
    await text(page, '已停用').waitFor()
    assert.deepEqual(errors, [])
    console.log('Standalone logs, pause, reconnect, filtered export, revoke, narrow layout passed')
  }, run => run('setup-code'), 'logs', { monitorLoopback: true })
} finally {
  server.close()
  await browser.close()
}
