import assert from 'node:assert/strict'
import { generateKeyPairSync } from 'node:crypto'
import { launch, withHost } from './runtime.mjs'
import { api, assign, button, field, identifier, member, noOverflow, secret, text, verify } from './live.mjs'
import { center } from './center-fixture.mjs'
import { envelope, exchange } from './device-wire.mjs'

async function activate(fixture, runtime, name, key) {
  const { publicKey, privateKey } = generateKeyPairSync('ed25519')
  const target = await fixture.install(publicKey.export({ format: 'jwk' }).x, name)
  const { device, enrollment, software } = target
  const call = async (op, body = {}, fields, expected = 'ok') => {
    const kid = op === 'enroll' ? 'enroll.' + enrollment.code.split('.')[0] : 'device.' + device.id
    const q = envelope(privateKey, kid, op, body, fields)
    const { data, trusted } = await exchange(runtime, q.packet)
    const reply = JSON.parse(data)
    assert.ok(trusted && reply.code === expected && reply.correlation === q.id, 'failed ' + op)
    return reply
  }
  await call('enroll', enrollment)
  const probe = await call('probe')
  const connected = await call('connect', { nonce: probe.body.nonce }, { generation: probe.generation })
  const live = { generation: connected.generation, session: connected.session }
  const { body } = await call('activate', { ...software, key, requestId: secret() }, live)
  const binding = { ...software, bindingId: body.bindingId, bindingGeneration: body.generation }
  const pulse = (grace, expected) => call('heartbeat', { ...binding, grace }, live, expected)
  return { target, id: software.installationId, pulse }
}

const browser = await launch()
try {
  await withHost('dist-license', async (url, code, runtime) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 800 }, hasTouch: true })
    page.setDefaultTimeout(25000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    const fixture = await center(admin, page, url, code)
    const { product } = await fixture.read()
    await fixture.change('policy', { features: product.features, grace: true })
    const key = await fixture.issue(3600, 3, 3)
    const a = await activate(fixture, runtime, '最早上线', key.key)
    const b = await activate(fixture, runtime, '第二台', key.key)
    const c = await activate(fixture, runtime, '最后上线', key.key)
    const first = (await a.pulse(true)).body
    await b.pulse(false)
    await c.pulse(true)
    const refreshed = (await a.pulse(true)).body
    assert.ok(refreshed.startedAt === first.startedAt && refreshed.refreshedAt > first.refreshedAt)
    await page.goto(url + '/console/licenses?product=' + fixture.productId + '&license=' + key.id)
    const row = v => page.getByRole('article', { name: '安装 ' + v.id })
    await text(page, '3 / 3 席').waitFor()
    await text(page, '3 台').waitFor()
    await row(a).getByText(/^最晚至 /).waitFor()
    await identifier(row(a), a.id).waitFor()
    assert.ok(!(await row(a).innerText()).includes(a.id))
    await text(row(b), '无有效窗口').waitFor()
    await noOverflow(page)
    await button(page, '调整上限').tap()
    await field(page, '并发上限').fill('2')
    await button(page, '预览变更').tap()
    const dialog = await verify(page, fixture.operator.password)
    await text(dialog, '将释放席位').waitFor()
    await text(dialog, '1 席').waitFor()
    await text(dialog, c.id).waitFor()
    assert.equal(await text(dialog, a.id).count(), 0)
    await noOverflow(page)
    await button(dialog, '确认执行').tap()
    await text(page, '2 / 2 席').waitFor()
    await text(row(a), '占位中').waitFor()
    await text(row(b), '占位中').waitFor()
    await text(row(c), '未占位').waitFor()
    await text(row(c), '已连接').waitFor()
    await c.pulse(true, 'seat_quota')
    await fixture.manage(a.target, 'offline')
    // The open page re-reads committed changes without manual refresh.
    await text(page, '1 / 2 席').waitFor()
    await text(row(a), '未连接').waitFor()
    await text(row(a), '未占位').waitFor()
    await c.pulse(true)
    await button(page, '刷新状态').tap()
    await text(page, '2 / 2 席').waitFor()
    await text(row(c), '占位中').waitFor()
    await noOverflow(page)
    assert.equal((await fixture.detail(key.id)).occupied, 2)
    await page.goto(url + '/console/products?product=' + fixture.productId)
    const installation = page.getByRole('group', { name: '安装 ' + a.id, exact: true })
    await identifier(installation, a.target.node.id).waitFor()
    await button(installation, '节点详情').tap()
    const profile = page.getByRole('dialog')
    await text(profile, '固定标识').waitFor()
    await identifier(profile, a.target.node.id).waitFor()
    assert.ok(!(await profile.innerText()).includes(a.target.node.id))
    await noOverflow(page)
    await button(profile, '关闭详情').tap()

    await api(page, url, 'iam/audit', undefined, 403)
    await page.goto(url + '/console/audit')
    await text(page, '没有访问权限').waitFor()
    const auditor = await browser.newPage({ viewport: { width: 320, height: 800 } })
    auditor.on('pageerror', e => errors.push(e.name))
    const viewer = await member(admin, auditor, url, 'reviewer', '核对记录')
    await assign(admin, url, viewer.id, '只读审计', ['platform.audit'])
    await auditor.goto(url + '/console/audit')
    assert.equal(await button(auditor, '人员操作').getAttribute('aria-pressed'), 'true')
    await button(auditor, '设备通讯').click()
    await field(auditor, '查找记录').fill('identity.device.heartbeat')
    await text(auditor, '拒绝').first().waitFor()
    await text(auditor, '成功').first().waitFor()
    await auditor.getByRole('article', { name: 'identity.device.heartbeat' })
      .filter({ has: text(auditor, '目标 ' + c.target.node.id) }).first().locator('summary').click()
    await text(auditor, '目标 ' + c.target.node.id).first().waitFor()
    assert.ok(!(await auditor.locator('body').innerText()).includes(key.key))
    await button(auditor, '全部').click()
    await field(auditor, '查找记录').fill(key.id)
    await text(auditor, 'licenses.limits').first().waitFor()
    await noOverflow(auditor)
    console.log('Shared node detail and separately authorized, redacted audit at 320 px passed')
    assert.deepEqual(errors, [])
    console.log('Seat order, grace, live connection and committed occupancy at 320 px passed')
  }, run => run('setup-code'), 'license', { devices: true })
} finally {
  await browser.close()
}
