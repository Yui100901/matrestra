import assert from 'node:assert/strict'
import { generateKeyPairSync } from 'node:crypto'
import { mkdtempSync, readFileSync, renameSync, rmSync } from 'node:fs'
import { cp } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { build } from 'vite'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, field, member, noOverflow, settledDialog, text, verify } from './live.mjs'
import { deviceAssembly, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

// Swap two real Vite outputs on the same origin, retaining the temporary
// host's data and cookies. No generated files in dist are modified.
const dir = mkdtempSync(join(tmpdir(), 'matrestra-recovery-'))
const tag = deviceAssembly('sensors')
const site = join(dir, 'site')
const next = join(dir, 'next')
const browser = await launch()
try {
  // Node 24.13 on Windows can terminate during recursive cpSync from a
  // non-ASCII checkout. Finish copying before starting the second build.
  await cp('dist-' + tag, site, { recursive: true })
  await build({ mode: tag, logLevel: 'error', build: {
    outDir: next, rolldownOptions: { output: { chunkFileNames: 'assets/next-[hash].js' } },
  } })
  assert.notEqual(readFileSync(join(site, 'index.html'), 'utf8'), readFileSync(join(next, 'index.html'), 'utf8'))
  await withHost(site, async (url, code, runtime) => {
    const admin = await browser.newPage()
    const context = await browser.newContext({ viewport: { width: 320, height: 830 } })
    const page = await context.newPage()
    page.setDefaultTimeout(15000)
    await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules)
    const actor = await member(admin, page, url, 'support', '维护员')
    const grant = await assign(admin, url, actor.id, '接入维护', [...registrarPoints, 'identity.rotate', 'identity.offline'])
    const definition = await api(page, url, 'nodes/types/publish', {
      definition: { name: '接入验证', kind: 'device', schema: sensorSchema },
    })
    const lamps = []
    for (const label of ['会议灯', '走廊灯', '值班灯']) lamps.push(await sensor(page, actor.password, runtime, url, definition, label))
    const target = lamps[1].node
    const saved = url + '/console/devices?node=' + target.id
    const ready = async () => {
      await text(page, target.name).first().waitFor()
      assert.equal(page.url(), saved)
      assert.ok(!(await page.locator('main').innerText()).includes(lamps[0].node.name))
      await noOverflow(page)
    }
    const writes = []
    let navigations = 0
    page.on('request', request => {
      if (request.isNavigationRequest()) navigations++
      const path = new URL(request.url()).pathname
      if (request.method() === 'POST' && /^\/api\/v1\/(devices|actions|batches)\//.test(path)) writes.push(path)
    })
    await page.goto(saved)
    await ready()
    await text(page, '在线').waitFor()
    await button(page, '轮换密钥').click()
    const input = field(page, '设备公钥')
    const draft = generateKeyPairSync('ed25519').publicKey.export({ format: 'jwk' }).x
    await input.fill(draft)
    // Finish loading the nodes page in a second tab, without its device
    // chunk. The shell's link can appear while the first page is still
    // loading, in which case stopping the host would test an asset failure.
    const old = await browser.newPage()
    old.setDefaultTimeout(15000)
    await api(old, url, 'login', { space: 'east', handle: 'support', password: actor.password })
    await old.goto(url + '/console/nodes?node=' + target.id)
    // Use the authorized menu search so the device chunk stays unloaded.
    await field(old, '查找菜单').fill('设备接入')
    const devices = old.getByRole('navigation', { name: '功能导航' }).getByRole('link', { name: '设备接入', exact: true })
    await devices.waitFor()
    await old.getByRole('heading', { name: target.name, exact: true }).waitFor()
    await runtime.restart(async () => {
      await text(page, '暂时无法连接服务').waitFor()
      await text(old, '暂时无法连接服务').waitFor()
      await page.getByText(/重新加载会丢失未保存的修改/).waitFor()
      await noOverflow(page)
      const cancel = page.waitForEvent('dialog').then(async dialog => {
        assert.equal(dialog.type(), 'beforeunload')
        await dialog.dismiss()
      })
      await Promise.all([cancel, button(page, '重新加载当前页').click()])
      renameSync(site, join(dir, 'previous'))
      renameSync(next, site)
    })
    const read = () => page.waitForResponse(r => r.url() === url + '/api/v1/devices' && r.status() === 200)
    async function slowReconnect(name = target.name) {
      const release = Promise.withResolvers()
      await page.route('**/api/v1/devices', async route => {
        await release.promise
        await route.continue()
      }, { times: 1 })
      const pending = page.waitForRequest(r => r.url() === url + '/api/v1/devices')
      try {
        await button(page, '重试连接').click()
        await pending
        await button(page, '重试连接').waitFor({ state: 'hidden' })
        assert.equal(await text(page, name).count(), 0)
        for (const op of ['预览接入影响', '强制下线', '轮换密钥', '确认执行']) assert.equal(await button(page, op).count(), 0)
      } finally {
        const done = read()
        release.resolve()
        await done
      }
    }
    await slowReconnect()
    await input.waitFor()
    assert.ok(await input.inputValue() === draft)
    assert.equal(navigations, 1)
    assert.equal(page.url(), saved)
    assert.ok(!(await page.evaluate(() => JSON.stringify([history.state, sessionStorage, localStorage]))).includes(draft))
    await button(page, '取消').click()
    await ready()
    await button(old, '重试连接').click()
    await devices.waitFor()
    const missing = old.waitForResponse(r => r.url().includes('/assets/') && r.status() === 404)
    await devices.click()
    await missing
    await text(old, '页面资源加载失败').waitFor()
    assert.equal(old.url(), saved)
    await button(old, '重新加载当前页').click()
    await text(old, target.name).first().waitFor()
    assert.equal(old.url(), saved)
    assert.equal(await old.getByRole('heading', { name: '登录', exact: true }).count(), 0)
    await old.close()
    await ready()
    await context.setOffline(true)
    await text(page, '当前网络已断开').waitFor()
    await context.setOffline(false)
    await slowReconnect()
    await ready()
    await button(page, '强制下线').waitFor()
    console.log(tag, 'version change, removed chunk, original target, login cookie and draft preserved')

    // An HTML proxy error can arrive before the parallel capability check.
    // The retry must not accept a click that the busy state would ignore.
    const capabilities = Promise.withResolvers()
    const parallel = /\/api\/v1\/(devices|me\/capabilities)$/
    await page.route(parallel, async route => {
      if (route.request().url().endsWith('/devices')) return route.fulfill({ status: 503, body: '<html>proxy</html>' })
      await capabilities.promise
      await route.continue()
    })
    const checked = page.waitForResponse('**/api/v1/me/capabilities')
    let disabled
    try {
      await button(page, '刷新状态').click()
      await text(page, '服务接口暂不可用').waitFor()
      disabled = await button(page, '重试读取').isDisabled()
    } finally {
      capabilities.resolve()
      await checked
      await page.unroute(parallel)
    }
    assert.ok(disabled, 'retry must be disabled during the pending capability check')
    await button(page, '重试读取').click()
    await ready()
    await page.route('**/api/v1/devices', route => route.abort('connectionreset'), { times: 1 })
    await button(page, '刷新状态').click()
    await text(page, '连接失败，请检查网络后重试').waitFor()
    await button(page, '重新加载当前页').click()
    await ready()
    assert.equal(navigations, 2)
    await page.route('**/api/v1/setup', route => route.fulfill({ status: 503, body: '' }), { times: 1 })
    await page.reload()
    await text(page, '服务接口暂不可用').waitFor()
    await button(page, '重试连接').click()
    await ready()
    await page.route('**/assets/index-*.js', route => route.abort('connectionreset'), { times: 1 })
    await page.reload()
    await page.getByRole('link', { name: '重新加载当前页' }).click()
    await ready()
    assert.deepEqual(writes, [])
    console.log('HTTP 503, network error, initial script and startup recovery passed')

    // The confirmation dialog lives outside the page. Neither a verified
    // ticket nor its original preview may be reused after an interruption.
    await button(page, '轮换密钥').click()
    await input.fill(draft)
    await button(page, '预览接入影响').click()
    await verify(page, actor.password)
    await context.setOffline(true)
    await text(page, '当前网络已断开').waitFor()
    await button(page, '确认执行').waitFor({ state: 'hidden' })
    await context.setOffline(false)
    await slowReconnect()
    await input.waitFor()
    assert.ok(await input.inputValue() === draft)
    await page.getByText(/原预览已关闭/).waitFor()
    assert.equal(await button(page, '确认执行').count(), 0)
    assert.deepEqual(writes.splice(0), ['/api/v1/devices/preview', '/api/v1/devices/review'])
    await button(page, '知道了').click()
    await button(page, '取消').click()
    await ready()

    // Delay a committed result past reconnect on a different device. The
    // late refresh must use the new connection and leave a newer draft alone.
    const other = lamps[2].node
    await page.goto(url + '/console/devices?node=' + other.id)
    await text(page, other.name).first().waitFor()
    await button(page, '强制下线').click()
    const late = await settledDialog(page)
    assert.equal(await button(late, '验证身份').count(), 0)
    const completed = Promise.withResolvers()
    const release = Promise.withResolvers()
    const applyPath = '**/api/v1/devices/apply'
    await page.route(applyPath, async route => {
      const response = await route.fetch()
      completed.resolve(response.status())
      await release.promise
      await route.fulfill({ response })
    })
    await button(late, '确认执行').click()
    assert.equal(await completed.promise, 200)
    await context.setOffline(true)
    await text(page, '当前网络已断开').waitFor()
    await context.setOffline(false)
    await slowReconnect(other.name)
    await text(page, '离线').waitFor()
    await button(page, '轮换密钥').click()
    await input.fill(draft)
    const refreshed = read()
    release.resolve()
    await refreshed
    await page.unroute(applyPath)
    await page.getByText(/已执行强制下线/).waitFor()
    assert.ok(await input.inputValue() === draft)
    await button(page, '取消').click()
    await text(page, '离线').waitFor()
    const disconnect = ['/api/v1/devices/preview', '/api/v1/devices/review', '/api/v1/devices/preview', '/api/v1/devices/apply']
    assert.deepEqual(writes.splice(0), disconnect)
    await page.goto(saved)
    await ready()

    // The host commits a real change. Lose only the response to the browser.
    await button(page, '强制下线').click()
    const confirm = await settledDialog(page)
    let applied
    await page.route('**/api/v1/devices/apply', async route => {
      applied = (await route.fetch()).status()
      await route.abort('connectionreset')
    }, { times: 1 })
    await button(confirm, '确认执行').click()
    await text(confirm, '连接失败，请检查网络后重试。请取消并重新核对。').waitFor()
    assert.equal(applied, 200)
    assert.ok(await button(confirm, '确认执行').isDisabled())
    const count = navigations
    await context.setOffline(true)
    await text(page, '当前网络已断开').waitFor()
    await context.setOffline(false)
    await Promise.all([read(), button(page, '重试连接').click()])
    assert.equal(navigations, count)
    await page.reload()
    await ready()
    await text(page, '离线').waitFor()
    assert.deepEqual(writes.splice(0), disconnect)

    // A fresh server-side authentication check must win over a retained page.
    await context.clearCookies()
    await button(page, '刷新状态').click()
    await text(page, '会话已失效，请重新登录').waitFor()
    assert.equal(await text(page, target.name).count(), 0)
    assert.equal(await button(page, '重试连接').count(), 0)
    assert.equal(page.url(), saved)
    await field(page, '空间标识').fill('east')
    await field(page, '账号').fill('support')
    await field(page, '密码').fill(actor.password)
    await button(page, '登录空间').click()
    await ready()
    // A new grant must revalidate this device, not erase a still-valid form.
    await button(page, '轮换密钥').click()
    await input.fill(draft)
    await context.setOffline(true)
    await text(page, '当前网络已断开').waitFor()
    const reader = await assign(admin, url, actor.id, '保留接入只读', ['identity.read'])
    await context.setOffline(false)
    await button(page, '重试连接').click()
    await input.waitFor()
    assert.ok(await input.inputValue() === draft)
    // Removing write access blocks the same form, even if reading is allowed.
    await context.setOffline(true)
    await text(page, '当前网络已断开').waitFor()
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await context.setOffline(false)
    await button(page, '重试连接').click()
    await page.getByText(/设备或权限已变化，未提交草稿/).waitFor()
    assert.equal(await input.count(), 0)
    assert.equal(await button(page, '预览接入影响').count(), 0)
    await button(page, '放弃草稿').click()
    await ready()
    assert.equal(await button(page, '轮换密钥').count(), 0)
    await api(admin, url, 'iam/bindings/revoke', { id: reader.id, revision: reader.revision })
    await text(page, '没有访问权限').waitFor()
    assert.equal(await text(page, target.name).count(), 0)
    assert.deepEqual(writes, [])
    console.log('Offline, lost apply response without replay, expiry, login and revoked access passed')
  }, run => run('setup-code'), tag, { devices: true })
} finally {
  await browser.close()
  rmSync(dir, { recursive: true })
}
