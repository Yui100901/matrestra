import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { launch, withHost } from './runtime.mjs'
import { policyDraft } from '../src/features/services/policyDraft.ts'
import { api, apply, assign, bootstrap, box, button, enable, field, member, noOverflow, text } from './live.mjs'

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
    const viewer = await browser.newPage()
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
    await field(user, '服务名称').fill('双地址入口')
    await field(user, '负责人').fill('东区')
    await field(user, '地址1目标').fill('https://example.invalid/?sample=never-park')
    await button(user, '暂存并返回列表').click()
    await button(user, '核对并继续编辑').click()
    assert.equal(await field(user, '服务名称').inputValue(), '双地址入口')
    assert.equal(await field(user, '负责人').inputValue(), '东区')
    assert.equal(await field(user, '地址1目标').inputValue(), '')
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
    await field(user, '负责人').fill('暂存负责人')
    await button(user, '暂存并返回列表').click()
    await button(user, '核对并继续编辑').click()
    assert.equal(await field(user, '负责人').inputValue(), '暂存负责人')
    assert.equal(await field(user, '地址1目标').inputValue(), 'http://127.0.0.1:' + servers[0].address().port + '/health')
    await button(user, '暂存并返回列表').click()
    await user.reload()
    await button(user, '登记服务').waitFor()
    assert.equal(await button(user, '核对并继续编辑').count(), 0)
    await viewer.goto(url + '/console/services')
    await button(viewer, '服务详情').click()
    await text(viewer, '已恢复').waitFor()
    for (const name of ['登记服务', '编辑策略', '立即探测']) assert.equal(await button(viewer, name).count(), 0)
    assert.deepEqual((await api(viewer, url, 'services')).sources, ['http', 'https'])
    await button(user, '登记服务').click()
    await field(user, '服务名称').fill('撤权后不可恢复')
    await button(user, '暂存并返回列表').click()
    await Promise.all([
      user.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/services' && r.request().method() === 'GET'),
      api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision }),
    ])
    await button(user, '核对并继续编辑').click()
    await text(user, '账号、授权或对象已变化，暂存内容已清除。').waitFor()
    assert.equal(await field(user, '服务名称').count(), 0)
    assert.equal(await button(user, '核对并继续编辑').count(), 0)
    assert.deepEqual(errors, [])
    console.log('Direct checks, threshold, incident continuity, read-only view and narrow layout passed')
  }, run => run('setup-code'), 'services', { monitorLoopback: true })
} finally {
  servers.forEach(server => server.close())
  await browser.close()
}
