import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { launch, withHost } from './runtime.mjs'
import { collaborate, readIncident, reviewIncident } from './service-incidents.mjs'
import { policyDraft } from '../src/features/services/policyDraft.ts'
import { api, assign, bootstrap, box, button, check, choose, enable, field, identifier, member, noOverflow, opaqueDialog, settledDialog, settledMenu, text, verifyCopy } from './live.mjs'
import { calendarDays, dateIn, moveDate, readCalendar, visibleDay } from '../src/features/account/week.ts'

assert.equal(moveDate('2026-12-28', 7), '2027-01-04')
assert.equal(dateIn('Asia/Shanghai', Date.parse('2026-12-22T16:30Z')), '2026-12-23')
const previous = { day: '2026-12-22', zone: 'UTC', page: 2, conflicts: true, inactive: true }
const calendar = search => readCalendar(new URLSearchParams(search), previous)
assert.deepEqual(calendar(''), { ...previous, invalid: false })
assert.deepEqual(calendar('day=2028-02-29&zone=Asia/Shanghai&inactive=1'), {
  day: '2028-02-29', zone: 'Asia/Shanghai', page: 1, conflicts: false, inactive: true, invalid: false,
})
for (const query of ['day=2026-02-29', 'day=1970-12-31', 'day=9999-01-01', 'day=2026-02-01&day=2026-02-02',
  'zone=%2B02:00', 'zone=Local', 'zone=No/Zone', 'zone=UTC&zone=UTC', 'conflicts=0&conflicts=1', 'inactive=other',
  'page=1&page=2', 'page=0', 'page=-2', 'page=1.5', 'page=1e4', 'page=99999999999999999']) {
  assert.ok(calendar(query).invalid, query)
}
const slot = (id, at, end, targets, enabled = true) => ({ id, name: '同名', enabled, targets, starts: [at], end })
const sample = (source, ...items) => ({ source, page: { days: [0, 100, 200, 300, 400, 500, 600, 700], items } })
const [today, next] = calendarDays([
  sample('services', slot('main', 40, 110, ['srv1']), slot('other', 50, 75, ['srv2'])),
  sample('ops', slot('a', 45, 0, ['srv1']), slot('b', 110, 0, ['srv1']), slot('c', 90, 0, ['srv3'])),
  sample('engine', slot('d', 90, 0, []), slot('e', 90, 0, ['srv3'], false), slot('f', 65, 0, ['srv1'])),
], true)
assert.deepEqual(today.filter(v => v.conflict).map(v => v.plan.id), ['main', 'a', 'f'])
assert.deepEqual(visibleDay(today, true), { total: 7, overlap: 3, rows: today.filter(v => v.conflict) })
assert.equal(visibleDay(next, true).rows.length, 0)
assert.equal(visibleDay(next, false).total, 2)
assert.deepEqual(next.map(v => v.plan.id), ['main', 'b'])
assert.equal(next.filter(v => v.conflict).length, 0)
const shared = Array.from({ length: 25 }, (_, i) => slot('g' + i, 45, 0, ['shared-node']))
const count = items => visibleDay(calendarDays([sample('engine', ...items)], false)[0], true).overlap
assert.equal(count(shared), 25)
assert.equal(count(shared.slice(0, 2)), 2)
assert.equal(count(shared.slice(0, 1)), 0)
const skipped = sample('services', slot('across', 45, 160, ['srv1']))
skipped.page.days[2] = 100
assert.deepEqual(calendarDays([skipped], false).slice(0, 3).map(day => day.length), [1, 0, 1])

const safe = policyDraft({ password: 'never-park', token: 'never-park', session: 'never-park',
  addresses: [{ target: 'https://test.example/?key=never-park', credential: 'never-park', proof: 'never-park' }] })
assert.ok(!JSON.stringify(safe).includes('never-park'))
const browser = await launch()
let broken = true
const servers = [0, 1].map(i => createServer((req, res) => {
  res.writeHead(i && broken ? 503 : 200)
  res.end('private body sentinel')
}))
for (const server of servers) {
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
}
try {
  await withHost('dist-services', async (url, code) => {
    const admin = await browser.newPage()
    const user = await browser.newPage({ viewport: { width: 320, height: 800 } })
    const viewerSession = await browser.newContext({ timezoneId: 'Pacific/Apia' })
    const viewer = await viewerSession.newPage()
    const errors = []
    for (const p of [user, viewer]) {
      p.setDefaultTimeout(15000)
      p.on('pageerror', error => errors.push(error.name))
      p.on('response', r => { if (r.status() >= 400) errors.push(new URL(r.url()).pathname) })
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'services')
    const editor = await member(admin, user, url, 'observer', '探测员')
    const reader = await member(admin, viewer, url, 'viewer', '值班员')
    const grant = await assign(admin, url, editor.id, '维护服务', ['services.read', 'services.create', 'services.manage', 'services.probe', 'iam.members'])
    await assign(admin, url, editor.id, '浏览服务', ['services.read'])
    await assign(admin, url, reader.id, '只读状态', ['services.read'])
    // Space administrators can add and revoke private probe targets without a restart.
    await api(user, url, 'services/networks', undefined, 403)
    await api(user, url, 'services/networks/apply', { revision: 0, networks: [] }, 403)
    await api(admin, url, 'services/networks/apply', { revision: 0, networks: ['169.254.169.254'] }, 400)
    const operator = await browser.newPage()
    const actor = await member(admin, operator, url, 'networker', '监控管理员')
    await assign(admin, url, actor.id, '管理监控', ['platform.modules', 'services.read', 'services.manage'])
    await operator.goto(url + '/console/services?networks=1')
    const networks = operator.getByRole('textbox', { name: '内网地址或网段' })
    await networks.fill('192.168.88.10/24')
    await operator.getByText(/请填写网络地址 192.168.88.0/).waitFor()
    await networks.fill('192.168.88.0/24\n192.168.88.10')
    await operator.getByText(/重叠，请合并/).waitFor()
    await networks.fill('192.168.88.10\n10.2.0.0/24')
    await button(operator, '预览放行变更').click()
    await button(operator, '确认保存').click()
    await text(operator, '已更新内网放行，下次探测直接生效。').waitFor()
    await operator.close()
    const approved = await api(admin, url, 'services/networks')
    assert.deepEqual(approved.networks, ['192.168.88.10/32', '10.2.0.0/24'])
    const monitors = (await api(admin, url, 'modules')).find(v => v.id === 'services')
    assert.equal(monitors.checks.find(v => v.code === 'extra_networks').count, approved.installed + 2)
    await api(admin, url, 'services/networks/apply', { revision: 0, networks: [] }, 409)
    const removal = { revision: approved.revision, networks: [] }
    const { token } = await api(admin, url, 'services/networks/preview', removal)
    await api(admin, url, 'services/networks/apply', { ...removal, token })
    await viewer.goto(url + '/console/services')
    await text(viewer, '你可以浏览授权范围内的服务。登记新服务需要单独授权。').waitFor()
    assert.equal(await button(viewer, '登记服务').count(), 0)
    await viewer.getByRole('link', { name: '查看我的权限' }).click()
    await viewer.waitForURL(url + '/console/capabilities')
    await button(viewer, '返回服务监控').click()
    await text(viewer, '当前权限下暂无可见记录').waitFor()
    // Reset the first directory request without synthesizing API data.
    await user.route('**/api/v1/services', route => route.abort('connectionreset'), { times: 1 })
    await user.goto(url + '/console/services')
    await button(user, '重试').waitFor()
    assert.equal(await text(user, '暂无可见记录').count(), 0)
    await button(user, '重试').click()
    await user.getByText(/填写负责人和第一个地址/).waitFor()
    assert.equal(await button(user, '登记服务').count(), 1)
    await noOverflow(user)
    await button(user, '登记服务').click()
    const writes = []
    user.on('request', req => {
      const path = new URL(req.url()).pathname
      if (/\/services\/(probe|apply|review)$/.test(path)) writes.push(path)
    })
    await user.getByText(/仅保留在本页签.*刷新、退出、切换空间.*不暂存目标、口令或审批信息/).waitFor()
    await field(user, '服务名称').fill('双地址入口')
    await user.setViewportSize({ width: 1440, height: 900 })
    const leave = await opaqueDialog(user, () => user.getByRole('link', { name: '工作台', exact: true }).click())
    await button(leave, '暂存后离开').waitFor()
    await button(leave, '继续编辑').click()
    await leave.waitFor({ state: 'hidden' })
    await user.setViewportSize({ width: 320, height: 800 })
    assert.equal(await field(user, '服务名称').inputValue(), '双地址入口')
    await field(user, '负责人').fill('东区')
    await field(user, '探测周期（秒）').fill('120')
    await field(user, '地址1目标').fill('https://example.invalid/?sample=never-park')
    await button(user, '暂存并返回列表').click()
    await button(user, '核对并继续编辑').click()
    assert.equal(await field(user, '服务名称').inputValue(), '双地址入口')
    assert.equal(await field(user, '负责人').inputValue(), '东区')
    assert.equal(await field(user, '探测周期（秒）').inputValue(), '120')
    assert.equal(await field(user, '地址1目标').inputValue(), '')
    await text(user, '地址 1 的目标需要重新填写。').waitFor()
    assert.deepEqual(writes, [])
    assert.ok(await button(user, '保存手动策略').isDisabled())
    for (const [i, server] of servers.entries()) {
      if (i) await button(user, '添加地址').click()
      const prefix = '地址' + (i + 1)
      const protocol = box(user, prefix + '协议')
      await protocol.scrollIntoViewIfNeeded()
      await protocol.press('Enter')
      await protocol.press('ArrowUp')
      await protocol.press('Enter')
      await field(user, prefix + '名称').fill(i === 0 ? '站点甲' : '站点乙')
      await field(user, prefix + '目标').fill('http://127.0.0.1:' + server.address().port + '/health')
    }
    await noOverflow(user)
    await button(user, '保存手动策略').click()
    await button(user, '立即探测').waitFor()
    assert.deepEqual(writes, ['/api/v1/services/apply'])
    const probe = async () => {
      const [response] = await Promise.all([
        user.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/services/probe'),
        button(user, '立即探测').click(),
      ])
      assert.equal(response.status(), 200)
      const detail = await response.json()
      assert.ok(!JSON.stringify(detail).includes('private body sentinel'))
      return detail
    }
    const first = await probe()
    assert.deepEqual(first.latest.map(o => o.status), [200, 503])
    await text(user, '未到阈值').waitFor()
    await button(user, '编辑策略').click()
    await field(user, '连续异常次数').fill('1')
    await button(user, '保存手动策略').click()
    const incident = await settledDialog(user)
    await incident.getByText(/未到阈值 → 告警中/).waitFor()
    assert.equal(await field(incident, '当前登录密码').count(), 0)
    await button(incident, '取消').click()
    await incident.waitFor({ state: 'hidden' })
    await button(user, '取消').click()
    assert.deepEqual(writes, ['/api/v1/services/apply', '/api/v1/services/probe'])
    await probe()
    await text(user, '告警中').waitFor()
    await identifier(user, first.incidents[0].id).waitFor()
    await verifyCopy(user, '复制告警编号', first.incidents[0].id)
    await noOverflow(user)
    await collaborate(user, first, actor)
    broken = false
    const recovered = await probe()
    assert.equal(recovered.incidents.length, 1)
    assert.equal(first.incidents[0].id, recovered.incidents[0].id)
    await text(user, '已恢复').waitFor()
    await reviewIncident(user, recovered)
    const location = user.getByRole('group', { name: '监控位置 站点甲', exact: true })
    await location.getByRole('img', { name: /站点甲响应耗时趋势/ }).waitFor()
    const [single] = await Promise.all([
      user.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/services/probe'),
      button(location, '探测此位置').click(),
    ])
    assert.equal(single.status(), 200)
    const after = await single.json()
    assert.equal(single.request().postDataJSON().addressId, recovered.policy.addresses[0].id)
    assert.equal(after.history.length, recovered.history.length + 1)
    assert.equal(after.latest[1].id, recovered.latest[1].id)
    assert.notEqual(after.latest[0].id, recovered.latest[0].id)
    const [summary] = (await api(user, url, 'services')).items
    assert.ok(summary.canManage && summary.canProbe)
    assert.deepEqual(summary.locations.map(v => v.latest.id), after.latest.map(v => v.id))
    assert.doesNotMatch(JSON.stringify(summary), /127\.0\.0\.1/)
    await choose(user, '筛选历史位置', '站点甲')
    await user.getByText(/观测历史 · 最近 7 条，匹配 4 条/).waitFor()
    await button(user, '近 1 小时').click()
    await button(user, '清除时间').click()
    await noOverflow(user)
    await button(user, '编辑策略').click()
    writes.length = 0
    await field(user, '负责人').fill('暂存负责人')
    await field(user, '地址2目标').fill('https://example.invalid/?sample=never-park')
    await button(user, '暂存并返回列表').click()
    await button(user, '核对并继续编辑').click()
    assert.equal(await field(user, '负责人').inputValue(), '暂存负责人')
    assert.equal(await field(user, '地址1目标').inputValue(), 'http://127.0.0.1:' + servers[0].address().port + '/health')
    await text(user, '地址 1 的目标已按当前权限重新读取。').waitFor()
    await text(user, '地址 2 的目标需要重新填写。').waitFor()
    assert.equal(await field(user, '地址2目标').inputValue(), '')
    assert.ok(await button(user, '保存手动策略').isDisabled())
    await noOverflow(user)
    await field(user, '地址2目标').fill('https://example.invalid')
    assert.ok(await button(user, '保存手动策略').isEnabled())
    assert.equal(await text(user, '地址 2 的目标需要重新填写。').count(), 0)
    assert.deepEqual(writes, [])
    await button(user, '暂存并返回列表').click()
    await user.reload()
    await button(user, '登记服务').waitFor()
    assert.equal(await button(user, '核对并继续编辑').count(), 0)
    await viewer.goto(url + '/console/services?service=invalid-selection')
    await viewer.getByText(/当前列表中无法查看指定服务/).waitFor()
    assert.equal(await button(viewer, '服务详情').count(), 0)
    await button(viewer, '显示全部服务').click()
    await viewer.waitForURL(url + '/console/services')
    await field(viewer, '筛选服务').fill('站点乙')
    await choose(viewer, '筛选探测方式', '手动探测')
    await choose(viewer, '筛选探测来源', 'HTTP')
    const row = viewer.getByRole('group', { name: '服务 双地址入口' })
    await row.waitFor()
    assert.equal(await button(row, '设置监控').count(), 0)
    assert.equal(await button(row, '立即探测').count(), 0)
    await button(viewer, '清空条件').click()
    await button(viewer, '服务详情').click()
    await text(viewer, '已恢复').waitFor()
    await readIncident(viewer)
    await button(viewer, '返回服务监控').click()
    await field(viewer, '筛选服务').fill('不存在的负责人')
    await text(viewer, '当前条件没有匹配结果').waitFor()
    assert.equal(await button(viewer, '刷新观测').count(), 0)
    await button(viewer, '账号菜单').click()
    await viewer.getByRole('menuitem', { name: '我的权限', exact: true }).click()
    await viewer.waitForURL(url + '/console/capabilities')
    await button(viewer, '返回服务监控').click()
    await text(viewer, '当前条件没有匹配结果').waitFor()
    assert.equal(await field(viewer, '筛选服务').inputValue(), '不存在的负责人')
    await button(viewer, '清空条件').click()
    await button(viewer, '服务详情').click()
    await text(viewer, '已恢复').waitFor()
    for (const name of ['登记服务', '编辑策略', '立即探测']) assert.equal(await button(viewer, name).count(), 0)
    assert.deepEqual((await api(viewer, url, 'services')).sources, ['http', 'https'])
    const policy = { ...recovered.policy, enabled: false, windowStart: Date.parse('2026-12-22T23:15Z'), windowEnd: Date.parse('2026-12-23T01:30Z') }
    await api(user, url, 'services/apply', { policy })
    await viewer.setViewportSize({ width: 320, height: 850 })
    await viewer.goto(url + '/console/home')
    await text(viewer.locator('main'), '计划周历').click()
    await field(viewer, '选择日期').fill('2011-12-30')
    await text(viewer, '周五 · 当地跳过此日').waitFor()
    await text(viewer, '在当前时区找不到所选日期，请选择其他日期。').waitFor()
    await button(viewer, '2011-12-31').click()
    await text(viewer, '2011-12-31 · 0 项').waitFor()
    await choose(viewer, '显示时区', 'UTC')
    await field(viewer, '选择日期').fill('2026-12-22')
    await text(viewer, '2026-12-22 · 1 项').waitFor()
    await button(viewer, '2026-12-23').click()
    await text(viewer, '2026-12-23 · 1 项').waitFor()
    assert.ok(!(await viewer.locator('main').innerText()).includes('127.0.0.1'))
    await noOverflow(viewer)
    await viewer.getByRole('link', { name: '查看来源' }).click()
    await identifier(viewer, policy.id).waitFor()
    await verifyCopy(viewer, '复制服务编号', policy.id)
    assert.equal(await button(viewer, '立即探测').count(), 0)
    await button(viewer, '返回计划周历').click()
    await text(viewer, '2026-12-23 · 1 项').waitFor()
    await button(viewer, '下周').click()
    await text(viewer, '2026-12-30 · 0 项').waitFor()
    // Same hours, separate HTTP services. Shanghai crosses midnight, UTC does not.
    for (const name of ['甲区检修', '乙区检修']) {
      const another = { ...policy, id: '', revision: 0, name, windowStart: Date.parse('2026-12-28T15:15Z'),
        windowEnd: Date.parse('2026-12-28T17:30Z'), addresses: policy.addresses.map(v => ({ ...v, id: '' })) }
      await api(user, url, 'services/apply', { policy: another })
    }
    await button(viewer, '刷新周历').click()
    await text(button(viewer, '2026-12-28'), '共 2 项').waitFor()
    await text(button(viewer, '2026-12-29'), '共 0 项').waitFor()
    await choose(viewer, '显示时区', 'Asia/Shanghai')
    await text(button(viewer, '2026-12-28'), '共 2 项').waitFor()
    await text(button(viewer, '2026-12-29'), '共 2 项').waitFor()
    await button(viewer, '2026-12-29').click()
    await check(viewer, '只看时间重叠').check()
    const hidden = text(viewer, '当天共 2 项 · 重叠 0 项 · 只看重叠 0 项')
    await hidden.waitFor()
    const filters = viewer.url()
    assert.deepEqual(Object.fromEntries(new URL(filters).searchParams), {
      day: '2026-12-29', zone: 'Asia/Shanghai', conflicts: '1', inactive: '0', page: '1',
    })
    await viewer.reload()
    await hidden.waitFor()
    assert.ok(await check(viewer, '只看时间重叠').isChecked())
    await text(button(viewer, '2026-12-29'), '重叠 0 项').waitFor()
    assert.equal(await viewer.getByRole('article').count(), 0)
    await noOverflow(viewer)
    await viewer.setViewportSize({ width: 1440, height: 900 })
    await viewer.getByRole('link', { name: '工作台', exact: true }).click()
    await viewer.waitForURL(url + '/console/home')
    await viewer.goBack()
    await hidden.waitFor()
    assert.equal(viewer.url(), filters)
    await viewer.goForward()
    await viewer.waitForURL(url + '/console/home')
    await viewer.getByRole('link', { name: '计划周历', exact: true }).first().click()
    await hidden.waitFor()
    assert.ok(await check(viewer, '只看时间重叠').isChecked())
    assert.equal(await field(viewer, '选择日期').inputValue(), '2026-12-29')
    await button(viewer, '查看当天全部').click()
    await text(viewer, '当天共 2 项 · 重叠 0 项 · 显示全部 2 项').waitFor()
    assert.equal(await viewer.getByRole('article').count(), 2)
    // Real service scopes keep the original policy visible to the recipient below.
    for (let i = 1; i <= 24; i++) {
      const another = { ...policy, id: '', revision: 0, name: '窗口' + i, windowStart: policy.windowStart + i * 60000,
        addresses: policy.addresses.map(v => ({ ...v, id: '' })) }
      await api(user, url, 'services/apply', { policy: another })
    }
    await choose(viewer, '显示时区', 'UTC')
    await field(viewer, '选择日期').fill('2026-12-22')
    const twentyFive = '当天共 25 项 · 重叠 0 项 · 显示全部 25 项'
    await text(viewer, twentyFive).waitFor()
    assert.equal(await viewer.getByRole('article').count(), 24)
    await viewer.locator('.ant-pagination-next button').click()
    await viewer.getByRole('article', { name: '窗口24' }).waitFor()
    const secondPage = viewer.url()
    assert.deepEqual(Object.fromEntries(new URL(secondPage).searchParams), {
      day: '2026-12-22', zone: 'UTC', conflicts: '0', inactive: '0', page: '2',
    })
    await viewer.reload()
    await text(viewer, twentyFive).waitFor()
    await viewer.getByRole('article', { name: '窗口24' }).waitFor()
    assert.equal(await viewer.getByRole('article').count(), 1)
    const copy = await viewerSession.newPage()
    const release = Promise.withResolvers()
    await copy.route('**/api/v1/services/week', async route => {
      await release.promise
      await route.continue()
    }, { times: 1 })
    const pending = copy.waitForRequest('**/api/v1/services/week')
    try {
      await copy.goto(secondPage)
      await pending
      assert.equal(copy.url(), secondPage)
    } finally { release.resolve() }
    await text(copy, twentyFive).waitFor()
    await copy.getByRole('article', { name: '窗口24' }).waitFor()
    assert.equal(await copy.getByRole('article').count(), 1)
    const adjusted = '部分周历参数无效或页码超出可见范围，已自动调整。'
    await copy.goto(url + '/console/calendar?day=2026-02-29&zone=Bad/Zone&conflicts=1&page=2&page=3&token=never-share')
    await text(copy, adjusted).waitFor()
    const safeQuery = new URL(copy.url()).searchParams
    assert.deepEqual([...safeQuery.keys()].sort(), ['conflicts', 'day', 'inactive', 'page', 'zone'])
    assert.equal(safeQuery.get('zone'), 'Pacific/Apia')
    assert.equal(safeQuery.get('day'), dateIn('Pacific/Apia'))
    assert.equal(safeQuery.get('conflicts'), '1')
    assert.equal(safeQuery.get('page'), '1')
    await copy.close()

    // Start in the same narrow, local-time context as the Shanghai switch.
    // Real arrow keys wrap to the end of the virtual list and unmount the
    // target. Reuse the open menu, then switch back as it is closing.
    await viewer.setViewportSize({ width: 320, height: 850 })
    await viewer.goto(url + '/console/calendar?day=2026-12-30&zone=UTC')
    await text(button(viewer, '2026-12-29'), '共 0 项').waitFor()
    const zone = box(viewer, '显示时区')
    await zone.press('Enter')
    const menu = await settledMenu(viewer, zone, '显示时区')
    const rows = menu.locator('.ant-select-item-option')
    const active = menu.locator('.ant-select-item-option-active:visible')
    const shanghai = text(rows, 'Asia/Shanghai')
    await shanghai.waitFor()
    await text(active, 'UTC').waitFor()
    // Wait for the highlighted row before wrapping back to the virtual list's end.
    await zone.press('ArrowUp')
    await text(active, 'Pacific/Apia').waitFor()
    await zone.press('ArrowUp')
    await text(active, 'Australia/Sydney').waitFor()
    await shanghai.waitFor({ state: 'detached' })
    await choose(viewer, '显示时区', 'Asia/Shanghai')
    await text(button(viewer, '2026-12-29'), '共 2 项').waitFor()
    await choose(viewer, '显示时区', 'UTC')
    await text(button(viewer, '2026-12-29'), '共 0 项').waitFor()
    assert.equal(await viewer.evaluate(() => scrollY), 0)

    await button(user, '登记服务').click()
    await field(user, '服务名称').fill('撤权后不可恢复')
    await button(user, '暂存并返回列表').click()
    await Promise.all([
      user.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/services' && r.request().method() === 'GET'),
      api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision }),
    ])
    await text(user, '账号、授权或对象已变化，暂存内容已清除。').waitFor()
    assert.equal(await field(user, '服务名称').count(), 0)
    assert.equal(await button(user, '核对并继续编辑').count(), 0)
    // An unrelated grant must not empty a parked object. Removing access
    // to that object must clear it even while another page is open.
    const manage = id => assign(admin, url, editor.id, '维护' + id.slice(-8), ['services.read', 'services.manage'],
      { project: 'inventory', environment: 'service', node: id, object: id })
    const firstGrant = await manage(policy.id)
    await user.goto(url + '/console/services?service=' + policy.id)
    await button(user, '编辑策略').click()
    await button(user, '暂存并返回列表').click()
    await button(user, '打开导航').click()
    await user.getByRole('link', { name: '工作台', exact: true }).filter({ visible: true }).click()
    await user.waitForURL(url + '/console/home')
    const other = (await api(user, url, 'services')).items.find(v => v.id !== policy.id)
    const checkGrant = () => user.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/me/capabilities')
    await Promise.all([checkGrant(), manage(other.id)])
    await user.goBack()
    await button(user, '核对并继续编辑').waitFor()
    await user.goForward()
    await Promise.all([checkGrant(), api(admin, url, 'iam/bindings/revoke', { id: firstGrant.id, revision: firstGrant.revision })])
    await user.goBack()
    await text(user, '账号、授权或对象已变化，暂存内容已清除。').waitFor()
    assert.equal(await button(user, '核对并继续编辑').count(), 0)
    assert.equal(await button(user, '编辑策略').count(), 0)
    const clerkSession = await browser.newContext({ viewport: { width: 320, height: 800 } })
    const creator = await clerkSession.newPage()
    const clerk = await member(admin, creator, url, 'clerk', '仅登记')
    const forbidden = []
    const observe = r => {
      const path = new URL(r.url()).pathname
      if (path.startsWith('/api/v1/services') || path.startsWith('/api/v1/iam/audit')) forbidden.push(path)
    }
    creator.on('request', observe)
    for (const path of ['services', 'audit?cause=unknown', 'missing']) {
      await creator.goto(url + '/console/' + path)
      await text(creator, '没有访问权限').waitFor()
      await noOverflow(creator)
      assert.equal(await button(creator, '登记服务').count(), 0)
      const home = path === 'services'
      const link = creator.getByRole('link', { name: home ? '返回工作台' : '查看我的权限', exact: true })
      await link.focus()
      await link.press('Enter')
      await creator.waitForURL(url + '/console/' + (home ? 'home' : 'capabilities'))
      await creator.getByRole('heading', { name: home ? '工作台' : '我的权限', exact: true }).waitFor()
    }
    assert.deepEqual(forbidden, [])
    creator.off('request', observe)
    await assign(admin, url, clerk.id, '只可登记', ['services.create'])
    let reads = 0
    creator.on('request', r => { if (new URL(r.url()).pathname === '/api/v1/services') reads++ })
    await creator.goto(url + '/console/services')
    await creator.getByText(/当前账号没有查看服务目录的权限/).waitFor()
    assert.equal(reads, 0)
    assert.equal(await button(creator, '登记服务').count(), 1)
    await noOverflow(creator)
    await creator.getByRole('link', { name: '查看我的权限' }).click()
    await creator.waitForURL(url + '/console/capabilities')
    await creator.goBack()
    await button(creator, '登记服务').waitFor()
    assert.equal(reads, 0)
    await assign(admin, url, clerk.id, '可查看指定服务', ['services.read'],
      { project: 'inventory', environment: 'service', node: policy.id, object: policy.id })
    await button(creator, '服务详情').waitFor()
    assert.equal(await button(creator, '服务详情').count(), 1)
    assert.ok(!(await creator.locator('main').innerText()).includes('乙区检修'))
    // A second tab uses the same cookie. A fresh login below stays on the
    // same JS page. Neither should inherit a parked draft from this session.
    await creator.setViewportSize({ width: 1280, height: 800 })
    await button(creator, '登记服务').click()
    await field(creator, '服务名称').fill('仅当前页签的试填')
    await field(creator, '地址1目标').fill('https://example.invalid/?draft=never-park')
    await button(creator, '暂存并返回列表').click()
    await button(creator, '核对并继续编辑').waitFor()
    const sibling = await clerkSession.newPage()
    await sibling.goto(secondPage)
    await text(sibling, '当天共 1 项 · 重叠 0 项 · 显示全部 1 项').waitFor()
    await text(sibling, adjusted).waitFor()
    assert.equal(new URL(sibling.url()).searchParams.get('page'), '1')
    assert.equal(await sibling.getByRole('article').count(), 1)
    await sibling.goto(filters)
    await text(sibling, '这一天没有可见的计划或维护窗口。').waitFor()
    assert.equal(await sibling.getByRole('article').count(), 0)
    await noOverflow(sibling)
    await sibling.goto(url + '/console/services')
    await button(sibling, '登记服务').waitFor()
    assert.equal(await button(sibling, '核对并继续编辑').count(), 0)
    await sibling.close()
    await button(creator, '核对并继续编辑').waitFor()
    await button(creator, '退出').click()
    await field(creator, '空间标识').fill('east')
    await field(creator, '账号').fill('clerk')
    await field(creator, '密码').fill(clerk.password)
    await button(creator, '登录空间').click()
    await creator.getByRole('link', { name: '服务监控', exact: true }).filter({ visible: true }).first().click()
    await button(creator, '登记服务').waitFor()
    assert.equal(await button(creator, '核对并继续编辑').count(), 0)
    await clerkSession.close()
    assert.deepEqual(errors, [])
    console.log('Direct checks, threshold, incident continuity, read-only view and narrow layout passed')
  }, run => run('setup-code'), 'services', { monitorLoopback: true })

  // A successful but empty maintenance source must not erase the requested
  // page while another source is temporarily unavailable. Vary only that
  // source's response, keeping real authorization and local day boundaries.
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 850 } })
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'services', 'engine')
    const user = await member(admin, page, url, 'rotator', '轮值员')
    await assign(admin, url, user.id, '查看周历', ['services.read', 'engine.read'])
    const query = { day: '2026-12-22', zone: 'UTC' }
    const week = await api(page, url, 'engine/week', query)
    const items = shared.map(v => ({ ...v, parent: 'graph', cron: '0 12 * * *', zone: 'UTC',
      starts: [Date.parse('2026-12-22T12:00Z')] }))
    let mode = 'offline'
    await page.route('**/api/v1/engine/week', route => {
      if (mode === 'offline') return route.abort('connectionreset')
      if (mode === 'denied') return route.fulfill({ status: 403, json: { code: 'permission_denied' } })
      return route.fulfill({ json: { ...week, items } })
    })
    const link = url + '/console/calendar?' + new URLSearchParams({ ...query, conflicts: '1', inactive: '1', page: '2' })
    await page.goto(link)
    await text(page, '定时执行图 · 连接失败，请检查网络后重试').waitFor()
    await text(page, '这一天没有可见的计划或维护窗口。').waitFor()
    assert.equal(page.url(), link)
    mode = 'online'
    await button(page, '重新读取').click()
    const matches = text(page, '当天共 25 项 · 重叠 25 项 · 只看重叠 25 项')
    await matches.waitFor()
    assert.equal(await page.getByRole('article').count(), 1)
    await page.reload()
    await matches.waitFor()
    assert.equal(page.url(), link)
    assert.ok(await check(page, '显示停用规则').isChecked())
    await noOverflow(page)
    mode = 'denied'
    await page.reload()
    await text(page, '定时执行图 · 当前账号无权执行此操作').waitFor()
    await text(page, '当天共 0 项 · 重叠 0 项 · 只看重叠 0 项').waitFor()
    assert.equal(new URL(page.url()).searchParams.get('page'), '1')
    assert.equal(await page.getByRole('article').count(), 0)
    console.log('Calendar multi-source retries, overlap filtering and access changes passed')
  }, run => run('setup-code'), 'complete')
} finally {
  servers.forEach(server => server.close())
  await browser.close()
}
