import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, member, noOverflow, secret, text } from './live.mjs'
import { adminPoints, commands, licenseCommand, product } from './commerce.mjs'

export async function checkCutoverReceipt(browser) {
  await withHost('dist-license', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    page.setDefaultTimeout(15000)
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'products', 'licenses')
    const actor = await member(admin, page, url, 'migration', '转入复核')
    await assign(admin, url, actor.id, '转入与核对', adminPoints)
    const save = commands(page, url, actor.password)
    const { id: productId } = await product(save, '转入样品')
    const now = Date.now()
    const cutover = {
      reference: 'LC-AABBCCDD00112233', previousState: 'active', expiresAt: now + 3600000,
      stoppedAt: now - 3000, offlineUntil: now - 1000, registrationDenied: true, heartbeatDenied: true, renewalDenied: true,
    }
    const issue = await save('licenses', { action: 'issue', requestId: secret(), productId, count: 1, cutover,
      terms: { durationSeconds: 0, bindingLimit: 3, seatLimit: 2, entitlements: ['pro'] } })
    const id = issue.ids[0]
    const detail = () => api(page, url, 'licenses/detail', { productId, id })
    const { license } = await detail()
    await save('licenses', licenseCommand(license, 'renew', { seconds: 3600 }))
    const renewed = await detail()
    assert.ok(renewed.license.expiresAt > cutover.expiresAt)
    const early = cutover.expiresAt - license.expiresAt
    assert.ok(early >= 0 && early < 1000)
    assert.deepEqual(renewed.cutoverReceipt, {
      issuedAt: license.issuedAt, expiresAt: license.expiresAt, durationSeconds: license.terms.durationSeconds, earlyMillis: early,
    })
    const route = url + '/console/licenses?product=' + productId + '&license=' + id
    await page.goto(route)
    await text(page, '旧许可转入记录').waitFor()
    const deadline = page.locator('dl > div').filter({ has: text(page, '首次转入截止') })
    await text(deadline, new Date(license.expiresAt).toISOString()).waitFor()
    await page.getByText(/当前截止与首次转入截止不同/).waitFor()
    await text(page, early ? '提前 ' + early + ' 毫秒' : '与旧合同一致（0 毫秒）').waitFor()
    await noOverflow(page)
    // An older server or incomplete issue history must not turn the
    // renewed deadline into an apparent original receipt.
    const routePattern = '**/licenses/detail'
    async function alteredDetail(alter) {
      await page.route(routePattern, async route => {
        const response = await route.fetch()
        const json = await response.json()
        alter(json)
        await route.fulfill({ response, json })
      }, { times: 1 })
      await page.reload()
      await text(page, cutover.reference).waitFor()
    }
    for (const broken of [false, true]) {
      await alteredDetail(json => {
        delete json.cutoverReceipt
        if (broken) json.cutover.expiresAt = 8640000000000001
      })
      await text(page, '无法核对首次转入截止').waitFor()
      if (broken) await text(page, '时间异常，请核对台账').waitFor()
      assert.equal(await deadline.count(), 0)
      await noOverflow(page)
    }
    for (const expiresAt of [0, 8640000000000001]) {
      await alteredDetail(json => {
        json.license.expiresAt = expiresAt
        if (!expiresAt) json.license.activatedAt = 0
      })
      await text(page, '当前许可时间异常，请核对台账').waitFor()
      await text(deadline, new Date(license.expiresAt).toISOString()).waitFor()
      assert.equal(await page.getByText(/1970-|Invalid Date|当前截止与首次转入截止不同/).count(), 0)
      await noOverflow(page)
    }
    // Exercise a real second page at phone width, then filter the archive
    // without changing entitlement state or relying on the current page.
    for (let n = 0; n < 10; n++) await save('licenses', licenseCommand((await detail()).license, 'renew', { seconds: 60 }))
    for (const action of ['revoke', 'archive']) await save('licenses', licenseCommand((await detail()).license, action))
    await page.setViewportSize({ width: 320, height: 844 })
    await page.goto(route)
    await text(page, '归档 · 修订 14').waitFor()
    await button(page, '仅续期').click()
    await text(page, '续期 · 修订 12').waitFor()
    await button(page, '更早变更').click()
    await text(page, '续期 · 修订 2').waitFor()
    assert.equal(await page.getByText(/^续期 · 修订/).count(), 1)
    assert.equal(await button(page, '更早变更').isDisabled(), true)
    await button(page, '较新变更').click()
    await text(page, '续期 · 修订 12').waitFor()
    await button(page, '仅缩期').click()
    await text(page, '没有符合条件的变更。').waitFor()
    assert.equal(await button(page, '更早变更').count(), 0)
    await button(page, '全部变更').click()
    await button(page, '更早变更').click()
    await text(page, '签发许可 · 修订 1').waitFor()
    assert.equal((await detail()).license.revision, 14)
    await noOverflow(page)
    console.log('Cutover receipt: original deadline preserved after renewal, missing history flagged, difference in milliseconds', early)
  }, run => run('setup-code'), 'license')
}

if (import.meta.main) {
  const browser = await launch()
  try { await checkCutoverReceipt(browser) } finally { await browser.close() }
}
