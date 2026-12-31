import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, button, check, enable, member, noOverflow, secret, settledDialog, text } from './live.mjs'
import { adminPoints, commands, licenseCommand, product, scope } from './commerce.mjs'

export async function checkLicenseEntitlements(browser) {
  await withHost('dist-license', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 854 } })
    page.setDefaultTimeout(20000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'products', 'licenses')
    const actor = await member(admin, page, url, 'subscriptions')
    await assign(admin, url, actor.id, '原有签发与上限', adminPoints)
    const save = commands(page, url, actor.password)
    const p = await product(save, '绘图软件', ['pro', 'export'].map(key => ({
      key, label: key, capability: 1, access: 'licensed', entitlement: key, seatMode: 'seat', highRisk: false, local: true,
    })))
    const result = await save('licenses', { action: 'issue', productId: p.id, requestId: secret(), count: 1,
      terms: { durationSeconds: 3600, bindingLimit: 3, seatLimit: 2, entitlements: ['pro'] } })
    const ref = { productId: p.id, id: result.ids[0] }
    const current = async () => (await api(page, url, 'licenses/detail', ref)).license
    const adjust = button(page, '调整权益')
    await page.goto(url + '/console/licenses?product=' + ref.productId + '&license=' + ref.id)
    await button(page, '调整上限').waitFor()
    assert.equal(await adjust.count(), 0)
    const grant = await assign(admin, url, actor.id, '仅本产品的权益', ['licenses.read', 'licenses.entitlements'], scope(p.id))
    await page.reload()
    await adjust.click()
    const preview = button(page, '预览变更')
    assert.ok(await preview.isDisabled())
    await check(page, 'pro').uncheck()
    assert.ok(await preview.isDisabled())
    await check(page, 'export').check()
    await preview.click()
    const cancel = await settledDialog(page)
    for (const name of ['新增权益', '移除权益', '调整后权益', '保留占位']) await text(cancel, name).waitFor()
    await noOverflow(page)
    await button(cancel, '取消').click()
    await cancel.waitFor({ state: 'hidden' })
    assert.deepEqual((await current()).terms.entitlements, ['pro'])
    await save('licenses', licenseCommand(await current(), 'renew', { seconds: 60 }))
    await preview.click()
    await page.getByText(/标识已占用或内容已被修改/).waitFor()
    await button(page, '核对最新修订').click()
    await button(page, '使用最新修订').click()
    assert.ok(await check(page, 'pro').isChecked())
    assert.ok(!await check(page, 'export').isChecked())
    assert.ok(await preview.isDisabled())
    await check(page, 'export').check()
    await preview.click()
    await acknowledge(page, '/licenses/review')
    await text(page, '调整权益成功 · 修订 3').waitFor()
    await button(page, '仅权益调整').click()
    await text(page, '调整权益 · 修订 3').waitFor()
    await text(page, '续期 · 修订 2').waitFor({ state: 'hidden' })
    const v = await current()
    assert.equal(v.terms.durationSeconds, 3660)
    assert.deepEqual(v.terms.entitlements, ['export', 'pro'])
    await noOverflow(page)
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await page.reload()
    await button(page, '调整上限').waitFor()
    assert.equal(await adjust.count(), 0)
    assert.deepEqual(errors, [])
    await page.close()
    await admin.close()
    console.log('Scoped entitlement delta, stale selection reset, filtered history, revocation and 320 px review passed')
  }, run => run('setup-code'), 'license')
}
