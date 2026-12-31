import assert from 'node:assert/strict'
import { once } from 'node:events'
import { createServer } from 'node:http'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, choose, enable, field, member, noOverflow, settledDialog, text, verifyCopy } from './live.mjs'

const browser = await launch()
let status = 200
const requests = []
const fixture = createServer((req, res) => {
  requests.push(req.url)
  res.writeHead(status)
  res.end('private diagnostic response')
})
fixture.listen(0, '127.0.0.1')
await once(fixture, 'listening')
try {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    const reader = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'services')
    const editor = await member(admin, page, url, 'operator', '项目维护人')
    const viewer = await member(admin, reader, url, 'visitor', '项目观察员')
    const read = ['projects.read', 'delivery.read', 'delivery.artifacts', 'services.read']
    await assign(admin, url, editor.id, '管理项目探测', [...read, 'projects.create', 'delivery.targets', 'services.create', 'services.manage', 'services.probe'])
    await assign(admin, url, viewer.id, '观察项目列表', read.filter(v => v !== 'services.read'))
    const monitor = await assign(admin, url, viewer.id, '观察项目探测', ['services.read'])
    const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '监控演示' } })
    const base = 'http://127.0.0.1:' + fixture.address().port
    const addresses = [
      { name: '健康检查', url: base + '/health' },
      { name: '带参数的入口', url: base + '/read?view=home' },
      { name: '不同地址', url: base + '/other' },
    ]
    await api(page, url, 'delivery/services/apply', { projectId: project.id, service: 'web', name: '网站',
      serviceType: 'WEB', revision: 0, products: [], addresses })
    const search = (filter = 'unhealthy') => api(reader, url, 'projects/search', {
      keyword: 'HEALTH', cards: true, offset: 0, limit: 1, filter,
    })
    assert.equal((await search()).total, 0)
    const link = url + '/console/projects?project=' + project.id + '&tab=delivery&panel=services'
    await page.goto(link)
    await verifyCopy(page, '复制访问地址 · 带参数的入口', addresses[1].url)
    await button(page, '全部访问地址').click()
    const shortcuts = await settledDialog(page)
    await verifyCopy(page, '复制访问地址 · 健康检查', addresses[0].url, shortcuts)
    await page.keyboard.press('Escape')
    await shortcuts.waitFor({ state: 'hidden' })
    await button(page, '地址探测').click()
    const dialog = await settledDialog(page)
    await button(dialog, '登记并探测').waitFor()
    await noOverflow(page)
    assert.deepEqual(requests, [])
    await choose(page, '访问地址', '带参数的入口 · ' + addresses[1].url)
    await dialog.getByText(/仅支持不带账号/).waitFor()
    assert.equal(await button(dialog, '登记并探测').count(), 0)
    await choose(page, '访问地址', '健康检查 · ' + addresses[0].url)
    await button(dialog, '登记并探测').click()
    await text(dialog, 'HTTP 200').waitFor()
    assert.deepEqual(requests, ['/health'])
    assert.equal((await search()).total, 0)
    status = 503
    await button(dialog, '立即探测').click()
    await text(dialog, 'HTTP 503').waitFor()
    await text(dialog, '近期变化').click()
    await dialog.getByText(/HTTP 200 · 有效/).waitFor()
    assert.ok(!(await dialog.innerText()).includes('private diagnostic response'))
    await noOverflow(page)
    await field(dialog, '探测间隔').fill('600')
    await button(dialog, '启用周期探测').click()
    const review = page.getByRole('dialog', { name: '确认探测设置' })
    await button(review, '确认执行').waitFor()
    assert.equal(await field(review, '当前登录密码').count(), 0)
    await button(review, '确认执行').click()
    await review.waitFor({ state: 'hidden' })
    await text(dialog, '每 600 秒').waitFor()
    await button(dialog, '暂停周期探测').click()
    await button(review, '确认执行').click()
    await review.waitFor({ state: 'hidden' })
    await text(dialog, '手动探测').waitFor()
    await choose(page, '访问地址', '不同地址 · ' + addresses[2].url)
    await button(dialog, '登记并探测').waitFor()
    assert.equal(await button(dialog, '立即探测').count(), 0)
    assert.equal((await api(page, url, 'services')).items.length, 1)
    const lookups = []
    reader.on('request', r => {
      if (r.url().endsWith('/services/matches')) lookups.push(r.postDataJSON())
    })
    const previous = requests.length
    await reader.goto(link)
    await reader.getByText(/异常 · HTTP 503/).waitFor()
    assert.deepEqual(lookups, [{ targets: [addresses[0].url, addresses[2].url] }])
    assert.equal(requests.length, previous)
    await noOverflow(reader)
    await button(reader, '地址探测').click()
    const view = await settledDialog(reader)
    await text(view, 'HTTP 503').waitFor()
    assert.equal(await button(view, '立即探测').count(), 0)
    assert.equal(await button(view, '启用周期探测').count(), 0)
    await reader.goto(url + '/console/home')
    const portal = reader.getByRole('article', { name: '监控演示 · 网站' })
    await portal.getByText(/异常 · HTTP 503/).waitFor()
    await verifyCopy(reader, '复制访问地址 · 健康检查', addresses[0].url, portal)
    await portal.getByRole('link', { name: '监控演示', exact: true }).click()
    await button(reader, '显示全部服务').waitFor()
    assert.equal(new URL(reader.url()).searchParams.get('focusService'), 'web')
    assert.equal(requests.length, previous)
    const found = await search()
    assert.equal(found.total, 1)
    assert.deepEqual(found.items[0].card.match, { service: 'web', name: '网站', count: 1 })
    assert.ok(!JSON.stringify(found).includes(base))
    await reader.setViewportSize({ width: 320, height: 700 })
    await reader.goto(url + '/console/projects')
    const keyword = field(reader, '搜索项目')
    await keyword.fill('/health')
    await keyword.press('Enter')
    const match = reader.getByRole('link', { name: '查看服务 · 网站', exact: true })
    await match.waitFor()
    await choose(reader, '筛选项目', '地址异常')
    await reader.getByText(/按可见地址的最近探测/).waitFor()
    await match.waitFor()
    await noOverflow(reader)
    await match.click()
    await button(reader, '显示全部服务').waitFor()
    assert.equal(new URL(reader.url()).searchParams.get('focusService'), 'web')
    assert.ok(!reader.url().includes('health'))
    await reader.goBack()
    await match.waitFor()
    assert.equal(await keyword.inputValue(), '/health')
    assert.ok(!reader.url().includes('health'))
    await api(admin, url, 'iam/bindings/revoke', { id: monitor.id, revision: monitor.revision })
    assert.equal((await search()).total, 0)
    assert.equal((await search('')).total, 1)
    const preview = await api(admin, url, 'modules/services/preview', { enable: false })
    await api(admin, url, 'modules/apply', { token: preview.token })
    assert.equal((await api(page, url, 'projects/search', { keyword: '', filter: 'unhealthy', cards: true })).total, 0)
    assert.equal(requests.length, previous)
    assert.ok(requests.length >= 2 && requests.every(v => v === '/health'))
    assert.deepEqual(errors, [])
    console.log('Scoped project address selection, manual probe, recent changes, start/stop scheduling and read-only visibility passed')
  }, run => run('setup-code'), 'complete', { monitorLoopback: true })
} finally {
  fixture.close()
  await browser.close()
}
