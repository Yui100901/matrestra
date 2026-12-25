import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { launch, withHost } from './runtime.mjs'
import { policyDraft } from '../src/features/services/policyDraft.ts'
import { api, apply, assign, bootstrap, box, button, check, choose, enable, field, member, noOverflow, text } from './live.mjs'
import { calendarDays, dateIn, moveDate, visibleDay } from '../src/features/account/week.ts'

assert.equal(moveDate('2026-12-28', 7), '2027-01-04')
assert.equal(dateIn('Asia/Shanghai', Date.parse('2026-12-22T16:30Z')), '2026-12-23')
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
    const viewer = await browser.newPage({ timezoneId: 'Pacific/Apia' })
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
    const grant = await assign(admin, url, editor.id, '维护服务', ['services.read', 'services.create', 'services.manage', 'services.probe'])
    await assign(admin, url, editor.id, '浏览服务', ['services.read'])
    await assign(admin, url, reader.id, '只读状态', ['services.read'])
    await user.goto(url + '/console/services')
    await button(user, '登记服务').click()
    const writes = []
    user.on('request', req => {
      const path = new URL(req.url()).pathname
      if (/\/services\/(probe|apply|review)$/.test(path)) writes.push(path)
    })
    await user.getByText(/仅保留在本页签.*刷新、退出、切换空间.*不暂存目标、口令或审批信息/).waitFor()
    await field(user, '服务名称').fill('双地址入口')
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
    assert.ok(await button(user, '预览策略').isDisabled())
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
    await button(user, '预览策略').click()
    await apply(user, editor.password)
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
    await probe()
    await text(user, '告警中').waitFor()
    await noOverflow(user)
    broken = false
    const recovered = await probe()
    assert.equal(recovered.incidents.length, 1)
    assert.equal(first.incidents[0].id, recovered.incidents[0].id)
    await text(user, '已恢复').waitFor()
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
    assert.ok(await button(user, '预览策略').isDisabled())
    await noOverflow(user)
    await field(user, '地址2目标').fill('https://example.invalid')
    assert.ok(await button(user, '预览策略').isEnabled())
    assert.equal(await text(user, '地址 2 的目标需要重新填写。').count(), 0)
    assert.deepEqual(writes, [])
    await button(user, '暂存并返回列表').click()
    await user.reload()
    await button(user, '登记服务').waitFor()
    assert.equal(await button(user, '核对并继续编辑').count(), 0)
    await viewer.goto(url + '/console/services')
    await button(viewer, '服务详情').click()
    await text(viewer, '已恢复').waitFor()
    for (const name of ['登记服务', '编辑策略', '立即探测']) assert.equal(await button(viewer, name).count(), 0)
    assert.deepEqual((await api(viewer, url, 'services')).sources, ['http', 'https'])
    const policy = { ...recovered.policy, enabled: false, windowStart: Date.parse('2026-12-22T23:15Z'), windowEnd: Date.parse('2026-12-23T01:30Z') }
    const windowReview = await api(user, url, 'services/review', { policy, proof: { password: editor.password } })
    await api(user, url, 'services/apply', { policy, token: windowReview.token })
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
    await text(viewer, '服务 ID　' + policy.id).waitFor()
    assert.equal(await button(viewer, '立即探测').count(), 0)
    await button(viewer, '返回计划周历').click()
    await text(viewer, '2026-12-23 · 1 项').waitFor()
    await button(viewer, '下周').click()
    await text(viewer, '2026-12-30 · 0 项').waitFor()
    // Same hours, separate HTTP services. Shanghai crosses midnight, UTC does not.
    for (const name of ['甲区检修', '乙区检修']) {
      const another = { ...policy, id: '', revision: 0, name, windowStart: Date.parse('2026-12-28T15:15Z'),
        windowEnd: Date.parse('2026-12-28T17:30Z'), addresses: policy.addresses.map(v => ({ ...v, id: '' })) }
      const proof = await api(user, url, 'services/review', { policy: another, proof: { password: editor.password } })
      await api(user, url, 'services/apply', { policy: another, token: proof.token })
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
    await text(button(viewer, '2026-12-29'), '重叠 0 项').waitFor()
    assert.equal(await viewer.getByRole('article').count(), 0)
    await noOverflow(viewer)
    await viewer.setViewportSize({ width: 1440, height: 900 })
    await viewer.getByRole('link', { name: '工作台', exact: true }).click()
    await viewer.getByRole('link', { name: '计划周历', exact: true }).first().click()
    await hidden.waitFor()
    assert.ok(await check(viewer, '只看时间重叠').isChecked())
    assert.equal(await field(viewer, '选择日期').inputValue(), '2026-12-29')
    await button(viewer, '查看当天全部').click()
    await text(viewer, '当天共 2 项 · 重叠 0 项 · 显示全部 2 项').waitFor()
    assert.equal(await viewer.getByRole('article').count(), 2)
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
    assert.deepEqual(errors, [])
    console.log('Direct checks, threshold, incident continuity, read-only view and narrow layout passed')
  }, run => run('setup-code'), 'services', { monitorLoopback: true })
} finally {
  servers.forEach(server => server.close())
  await browser.close()
}
