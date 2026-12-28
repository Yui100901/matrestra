import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { assign, button, noOverflow, settledDialog, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'

const browser = await launch()
try {
  await withConnectedServer(browser, 'ops', async ({ admin, page, host, user, target, config, url, call }) => {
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
    await noOverflow(page)
    assert.deepEqual(errors, [])
    console.log('Credential use, registered SSH check, rotation review and own task history passed')
  }, ['services', 'logs', 'ops'], { viewport: { width: 1440, height: 900 } })
} finally { await browser.close() }
