import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { acknowledge, api, button, check, enable, field, noOverflow, settledDialog, text, verify } from './live.mjs'
import { commands, product } from './commerce.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'

export async function parkTerms(page, values = { '时长': '16' }) {
  const requests = []
  function watch(request) {
    const path = new URL(request.url()).pathname
    if (/\/(authenticator|login|preview|review|apply)(\/|$)/.test(path)) requests.push(path)
  }
  page.on('request', watch)
  await button(page, '签发许可').click()
  for (const [name, value] of Object.entries(values)) await field(page, name).fill(value)
  await check(page, 'pro').check()
  await noOverflow(page)
  await button(page, '暂存条款').click()
  await text(page, '条款已暂存，尚未签发').waitFor()
  assert.equal(await page.getByRole('dialog').count(), 0)
  await noOverflow(page)
  await button(page, '继续编辑条款').click()
  for (const [name, value] of Object.entries(values)) assert.equal(await field(page, name).inputValue(), value)
  assert.ok(await check(page, 'pro').isChecked())
  page.off('request', watch)
  assert.deepEqual(requests, [])
}

export async function licenseApprovals(browser) {
  await withHost('dist-license', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 390, height: 850 } })
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(page, url, 'login', { space: 'default', handle: 'root', password })
    await api(page, url, 'me/password/skip', {})
    assert.equal((await api(page, url, 'me')).member.installationRoot, true)
    await enable(page, url, 'catalog', 'nodes', 'identity', 'products', 'licenses')
    const p = await product(commands(page, url, password), '授权产品')
    const list = url + '/console/licenses?product=' + p.id
    const reviews = []
    const writes = []
    page.on('request', request => {
      const path = new URL(request.url()).pathname
      if (path.endsWith('/licenses/review')) {
        const data = request.postDataJSON()
        reviews.push([data.change.action, !!data.proof])
      }
      if (path.endsWith('/licenses/apply')) {
        const data = request.postDataJSON()
        writes.push([data.change.action, !!data.token])
      }
    })
    await page.goto(list)
    await parkTerms(page)
    const [proposed] = await Promise.all([page.waitForRequest('**/api/v1/licenses/preview'), button(page, '预览变更').click()])
    const issue = proposed.postDataJSON()
    const dialog = await settledDialog(page)
    const renamed = await api(page, url, 'products/apply', { change: { action: 'rename', id: p.id, revision: p.revision, name: '产品改名' } })
    await field(dialog, '当前登录密码').fill(password)
    await button(dialog, '验证身份').click()
    await text(dialog, '影响已变化，请取消并重新预览。').waitFor()
    assert.deepEqual(reviews, [])
    assert.deepEqual(writes, [])
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    // The first recheck can also pass just before another change commits.
    // The issued ticket must be cancelled before execution is offered.
    await button(page, '预览变更').click()
    await field(dialog, '当前登录密码').fill(password)
    await page.route('**/api/v1/licenses/review', async route => {
      await api(page, url, 'products/apply', { change: { action: 'rename', id: p.id, revision: renamed.revision, name: '产品再改名' } })
      await route.continue()
    }, { times: 1 })
    const [cancelled] = await Promise.all([
      page.waitForResponse('**/api/v1/me/confirmations/cancel'), button(dialog, '验证身份').click(),
    ])
    assert.equal(cancelled.status(), 200)
    const { token } = cancelled.request().postDataJSON()
    assert.ok(token)
    await api(page, url, 'licenses/apply', { change: issue, token }, 403)
    await text(dialog, '影响已变化，请取消并重新预览。').waitFor()
    assert.equal(await button(dialog, '确认执行').count(), 0)
    assert.deepEqual(reviews, [['issue', true]])
    assert.deepEqual(writes, [])
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    await button(page, '预览变更').click()
    await verify(page, password)
    // Lose a successful issue response. The UI must recover with the very
    // same command, no second approval and no second copy of the credential.
    let committed = false
    await page.route('**/api/v1/licenses/apply', async route => {
      const response = await route.fetch()
      committed = response.ok()
      await route.abort('connectionreset')
    }, { times: 1 })
    await button(dialog, '确认执行').click()
    await dialog.getByText(/连接失败/).waitFor()
    assert.ok(committed)
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    await button(page, '核对原请求').click()
    await page.getByText(/已核对原回执/).waitFor()
    await text(page, '共 1 份').waitFor()
    assert.equal(await field(page, '本次签发密钥').count(), 0)
    assert.deepEqual(reviews, [['issue', true], ['issue', true]])
    assert.deepEqual(writes, [['issue', true], ['issue', false]])
    const receipt = await api(page, url, 'licenses/apply', { change: issue })
    assert.ok(receipt.repeated && !receipt.keys?.length && receipt.ids.length === 1)
    const { secret } = await api(page, url, 'me/authenticator/begin', { password })
    await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
    assert.ok((await api(page, url, 'me/authenticator')).enabled)
    await page.goto(list)
    await parkTerms(page)
    await button(page, '预览变更').click()
    await field(dialog, '当前登录密码').waitFor()
    await field(dialog, '动态码').waitFor()
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    await button(page, '取消').click()
    const next = { ...issue, requestId: crypto.randomUUID() }
    await api(page, url, 'licenses/review', { change: next, proof: { password } }, 403)
    await api(page, url, 'licenses/apply', { change: next, requiresProof: false }, 400)
    // A list visit owns its unsigned terms. Cancelling the detail
    // navigation keeps them. Leaving must never sign or save the draft.
    const before = [reviews.length, writes.length]
    await button(page, '许可详情').click()
    await text(page, '离开许可清单将清除暂存条款，尚未签发任何密钥。').waitFor()
    await button(dialog, '继续编辑').click()
    await dialog.waitFor({ state: 'hidden' })
    assert.equal(page.url(), list)
    await button(page, '继续编辑条款').click()
    assert.equal(await field(page, '时长').inputValue(), '16')
    await button(page, '取消').click()
    await button(page, '许可详情').click()
    await button(dialog, '清除并离开').click()
    await button(page, '缩期').waitFor()
    assert.deepEqual([reviews.length, writes.length], before)
    await button(page, '缩期').click()
    await button(page, '预览变更').click()
    await acknowledge(page, '/licenses/review')
    for (const name of ['吊销许可', '归档']) {
      await button(page, name).click()
      await acknowledge(page, '/licenses/review')
    }
    await button(page, '许可详情').click()
    await button(page, '清理归档').click()
    await text(dialog, '归档早于').waitFor()
    await acknowledge(page, '/licenses/review')
    await text(page, '共 0 份').waitFor()
    assert.deepEqual(reviews.slice(2), [['shorten', false], ['revoke', false], ['archive', false], ['cleanup', false]])
    await api(page, url, 'licenses/detail', { productId: p.id, id: receipt.ids[0] }, 403)
    const west = await api(page, url, 'spaces', { name: '独立空间', slug: 'west' })
    await api(page, url, 'me/switch', { id: west.id })
    await api(page, url, 'licenses/apply', { change: issue }, 403)
    await api(page, url, 'licenses/review', { change: next }, 403)
    await page.close()
    assert.deepEqual(errors, [])
    console.log('Installation root issue, stale product, lost credential response, MFA, cleanup and cross-space denial passed')
  }, undefined, 'license')
}
