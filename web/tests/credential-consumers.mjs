import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { api, assign, button, noOverflow, settledDialog, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'

const browser = await launch()
try {
  await withConnectedServer(browser, 'ops', async ({ admin, page, host, user, target, config, url, call, change, serverAccess }) => {
    const errors = []
    page.on('pageerror', err => errors.push(err.message))
    await assign(admin, url, user.id, '任务核对', ['nodes.read', 'ops.read', 'ops.command', 'ssh.read', 'ssh.use'])
    const original = (await call('vault')).find(v => v.id === config.credentialId)
    const credential = { id: original.id, revision: original.revision }
    const path = url + '/console/vault?credential=' + original.id
    await page.goto(path)
    const location = page.getByRole('link', { name: '查看接入', exact: true })
    const href = new URL(await location.getAttribute('href'), url)
    assert.equal(href.searchParams.get('server'), target.nodeId)
    assert.equal(href.searchParams.get('tab'), 'ssh')
    const checks = await call('vault/usage', credential)
    assert.equal(checks.current.length, 1)
    assert.equal(checks.current[0].canVerify, true)
    assert.ok(!JSON.stringify(checks).includes(host.password))
    assert.ok(!JSON.stringify(checks).includes(host.pin))
    assert.ok(!JSON.stringify(checks).includes('127.0.0.1'))
    await button(page, '验证连接').click()
    await page.getByText(/连接成功 · /).waitFor()
    assert.equal((await host.control()).commands, 0)
    await button(page, '轮换').click()
    const review = await settledDialog(page)
    await text(review, '可见的当前版本绑定（1）').waitFor()
    await text(review, 'SSH 接入 · 验证机房').waitFor()
    await page.keyboard.press('Escape')
    await review.waitFor({ state: 'hidden' })
    const definition = { name: '核对引用', kind: 'command', nodes: [target.nodeId], command: 'kernel', threshold: 1, batches: [1] }
    const { id } = await call('ops/preview', { action: 'run', definition })
    const { token } = await call('ops/review', { id })
    const run = await call('ops/apply', { id, token })
    await button(page, '刷新位置').click()
    await button(page, '本人历史（1）').click()
    await text(page, definition.name).waitFor()
    const link = page.getByRole('link', { name: '查看任务', exact: true })
    assert.equal(new URL(await link.getAttribute('href'), url).searchParams.get('run'), run.runId)
    assert.equal(await button(page, '验证连接').count(), 0)
    // A revision change in another tab makes the current usage query stale.
    // Recovery must refresh the credential first and never re-run a probe.
    let probes = 0
    page.on('request', r => { if (new URL(r.url()).pathname.endsWith('/vault/usage/check')) probes++ })
    const updated = await change('vault', { action: 'rotate', ...credential }, { value: host.password })
    const [conflict] = await Promise.all([page.waitForResponse('**/vault/usage'), button(page, '刷新位置').click()])
    assert.equal(conflict.status(), 409)
    await text(page, '凭据修订已变化，请重新加载凭据和使用位置。').waitFor({ timeout: 5000 })
    assert.equal(await link.count(), 0)
    assert.equal(await location.count(), 0)
    const [fresh] = await Promise.all([page.waitForResponse('**/vault/usage'), button(page, '重新加载凭据').click()])
    assert.equal(fresh.status(), 200)
    assert.equal(fresh.request().postDataJSON().revision, updated.revision)
    await location.waitFor()
    await text(page, 'v1 · 旧版本').waitFor()
    assert.equal(await page.getByText(/连接成功 · /).count(), 0)
    await api(admin, url, 'iam/bindings/revoke', { id: serverAccess.id, revision: serverAccess.revision })
    const [denied] = await Promise.all([page.waitForResponse('**/vault/usage'), button(page, '刷新位置').click()])
    assert.equal(denied.status(), 403)
    await text(page, '当前无权查看使用位置，请核对凭据管理权限，恢复后重新加载凭据。').waitFor()
    assert.equal(await location.count(), 0)
    assert.equal(await link.count(), 0)
    await assign(admin, url, user.id, '重新授权使用位置', ['vault.manage'])
    await button(page, '重新加载凭据').click()
    await location.waitFor()
    assert.equal(await button(page, '验证连接').count(), 0)
    assert.equal(probes, 0)
    await noOverflow(page)
    assert.deepEqual(errors, [])
    console.log('Credential use, SSH check, rotation, revocation, scoped recovery without probing and own task history passed')
  }, ['services', 'logs', 'ops'], { viewport: { width: 1440, height: 900 } })
} finally { await browser.close() }
