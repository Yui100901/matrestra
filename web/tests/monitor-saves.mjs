import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { acknowledge, api, assign, button, check, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'

async function enter(page, url, name, viaLink = false) {
  await page.goto(url + '/console/services' + (viaLink ? '?register=1' : ''))
  if (!viaLink) await button(page, '登记服务').click()
  await field(page, '服务名称').fill(name)
  await field(page, '负责人').fill('东区')
  await choose(page, '地址1协议', 'HTTP')
  await field(page, '地址1名称').fill('探测点')
  await field(page, '地址1目标').fill(url + '/readyz')
}

async function routine(page, url, name, viaLink = false) {
  const calls = [], unexpected = []
  const observe = req => {
    const path = new URL(req.url()).pathname
    if (!path.startsWith('/api/v1/')) return
    if (/\/(authenticator|confirmations|login)(\/|$)/.test(path) || /"(password|proof|code)"\s*:/.test(req.postData() || '')) unexpected.push(path)
    if (/\/(logs|services)\/(apply|review|probe|open)$/.test(path)) calls.push(path)
  }
  page.on('request', observe)
  async function save(label, feature) {
    const path = '/api/v1/' + feature + '/apply'
    const [r] = await Promise.all([page.waitForResponse('**' + path), button(page, label).evaluate(b => { b.click(); b.click() })])
    assert.equal(r.status(), 200)
    if (feature === 'services' && !r.request().postDataJSON().policy.id) {
      assert.match(r.request().postDataJSON().requestId, /^[0-9a-f-]{36}$/)
    }
    assert.deepEqual(calls.splice(0), [path])
    assert.ok(!Object.hasOwn(r.request().postDataJSON(), 'token'))
    assert.equal(await page.getByRole('dialog').count(), 0)
    return r.json()
  }
  await enter(page, url, name, viaLink)
  let policy = await save('保存手动策略', 'services')
  await page.waitForURL(url => !url.searchParams.has('register'))
  await button(page, '编辑策略').click()
  await field(page, '负责人').fill('轮值')
  policy = await save('保存手动策略', 'services')
  await button(page, '立即探测').waitFor()
  assert.equal(policy.revision, 2)
  const detail = () => api(page, url, 'services/detail', { id: policy.id })
  assert.deepEqual((await detail()).history, [])
  assert.equal(policy.enabled, false)
  await page.goto(url + '/console/logs')
  await button(page, '登记日志源').click()
  await field(page, '来源名称').fill(name)
  await field(page, '目标标识').fill(policy.id)
  const first = await save('保存日志源', 'logs')
  assert.equal(first.enabled, false)
  const row = text(page, name).locator('../..')
  await text(row, '已停用').waitFor()
  assert.equal(await button(row, '查看日志').count(), 0)
  await button(row, '设置').click()
  await field(page, '来源名称').fill(name + '日志')
  const source = await save('保存日志源', 'logs')
  const current = async () => (await api(page, url, 'logs')).items.find(v => v.id === source.id)
  assert.equal((await current()).available, false)
  assert.equal(source.id, first.id)
  assert.equal(source.revision, 2)
  assert.deepEqual(unexpected, [])
  const log = text(page, source.name).locator('../..')
  await button(log, '设置').click()
  await page.getByRole('switch', { name: '允许采集' }).click()
  await button(page, '保存并启用').click()
  const dialog = await settledDialog(page)
  await dialog.getByText(/采集人/).waitFor()
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal((await current()).revision, 2)
  assert.deepEqual(calls, [])
  await button(page, '保存并启用').click()
  await acknowledge(page, '/logs/review')
  await button(log, '查看日志').waitFor()
  assert.deepEqual(calls.splice(0), ['/api/v1/logs/review', '/api/v1/logs/apply'])
  await button(log, '设置').click()
  await button(page, '更新采集授权').click()
  await acknowledge(page, '/logs/review')
  assert.equal((await current()).revision, 4)
  assert.deepEqual(calls.splice(0), ['/api/v1/logs/review', '/api/v1/logs/apply'])
  await page.goto(url + '/console/services?service=' + policy.id)
  await button(page, '编辑策略').click()
  const schedule = check(page, '按当前成员权限定时探测')
  await schedule.check()
  const enable = button(page, '保存并启用定时探测')
  await enable.click()
  const review = await settledDialog(page)
  await text(review, url + '/readyz').waitFor()
  await review.getByText(/定时探测人/).waitFor()
  await noOverflow(page)
  await button(review, '取消').click()
  await review.waitFor({ state: 'hidden' })
  assert.equal((await detail()).policy.enabled, false)
  assert.deepEqual(calls, [])
  await enable.click()
  await acknowledge(page, '/services/review')
  await button(page, '编辑策略').click()
  await schedule.uncheck()
  await button(page, '保存并关闭定时探测').click()
  await acknowledge(page, '/services/review')
  const latest = (await detail()).policy
  assert.equal(latest.enabled, false)
  assert.equal(latest.revision, 4)
  assert.deepEqual(calls, ['/api/v1/services/review', '/api/v1/services/apply', '/api/v1/services/review', '/api/v1/services/apply'])
  assert.deepEqual(unexpected, [])
  page.off('request', observe)
  return { policy: latest, source: await current() }
}

async function lostReceipt(page, url) {
  await enter(page, url, '回执丢失', true)
  let firstKey
  const save = button(page, '保存手动策略')
  await page.route('**/api/v1/services/apply', async route => {
    firstKey = route.request().postDataJSON().requestId
    const inserted = await route.fetch()
    assert.equal(inserted.status(), 200)
    await route.abort('connectionreset')
  }, { times: 1 })
  await save.click()
  await page.getByText(/连接失败/).waitFor()
  const [retry] = await Promise.all([page.waitForResponse('**/api/v1/services/apply'), save.click()])
  assert.match(firstKey, /^[0-9a-f-]{36}$/)
  assert.equal(retry.request().postDataJSON().requestId, firstKey)
  assert.equal(retry.status(), 409)
  assert.equal((await api(page, url, 'services')).items.filter(v => v.name === '回执丢失').length, 1)
  await button(page, '取消').click()
  await page.waitForURL(url => !url.searchParams.has('register'))
  await page.reload()
  await button(page, '登记服务').waitFor()
  assert.equal(await field(page, '服务名称').count(), 0)
}

export async function monitorSaves(browser) {
  await withHost('dist-logs', async (url, _, runtime) => {
    const root = await browser.newPage()
    const writer = await browser.newPage({ viewport: { width: 320, height: 850 } })
    const errors = []
    for (const page of [root, writer]) {
      page.setDefaultTimeout(15000)
      page.on('pageerror', e => errors.push(e.name))
    }
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(root, url, 'login', { space: 'default', handle: 'root', password })
    await api(root, url, 'me/password/skip', {})
    await enable(root, url, 'catalog', 'services', 'logs')
    const actor = await member(root, writer, url, 'collector', '运维', 'default')
    const grant = await assign(root, url, actor.id, '观测维护', ['services.read', 'services.create', 'services.manage',
      'services.probe', 'logs.read', 'logs.create', 'logs.collect', 'logs.manage'])
    let original
    for (const [page, login, name] of [[writer, actor.password, '普通成员'], [root, password, '安装管理员']]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === root)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await routine(page, url, name)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      original = await routine(page, url, name + '已绑定', true)
    }
    await lostReceipt(writer, url)
    await api(root, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    const { policy, source: { id, revision, name, kind, target, selector } } = original
    const source = { id, revision, name, kind, target, selector, enabled: false }
    await api(writer, url, 'logs/apply', { source }, 403)
    await api(writer, url, 'services/apply', { policy }, 403)
    await api(writer, url, 'logout', {})
    await api(writer, url, 'logs/apply', { source }, 401)
    await api(writer, url, 'services/apply', { policy }, 401)
    const other = await api(root, url, 'spaces', { name: '其他空间', slug: 'west' })
    await api(root, url, 'me/switch', { id: other.id })
    await api(root, url, 'logs/apply', { source }, 403)
    await api(root, url, 'services/apply', { policy }, 403)
    assert.deepEqual((await api(root, url, 'logs')).items, [])
    assert.deepEqual((await api(root, url, 'services')).items, [])
    assert.deepEqual(errors, [])
    await writer.close()
    await root.close()
    console.log('Manual service and disabled source saves for member and root with and without MFA, impact, response loss and isolation passed')
  }, undefined, 'logs', { monitorLoopback: true })
}
