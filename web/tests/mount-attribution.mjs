import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { assign, button, noOverflow, settledDialog, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'

const browser = await launch()
try {
  await withConnectedServer(browser, 'ops', async ({ admin, page, host, user, url, call, target }) => {
    const id = target.nodeId
    const route = 'ssh/metrics/mount-attribution'
    await call(route, { target, mount: '/run', sampledAt: 1 }, 403)
    await assign(admin, url, user.id, '管理运维目录', ['nodes.read', 'ops.read', 'ops.configure', 'ssh.read', 'ssh.use', 'ssh.collect'])
    const { policy } = await call('ops/settings', { id })
    policy.root = '/run/ops'
    const { token } = await call('ops/settings/review', policy)
    await call('ops/settings/apply', { policy, token })
    await host.control('full-disks')
    await page.goto(url + '/console/servers?server=' + id + '&tab=metrics')
    await button(page, '立即采集').click()
    await text(page, '/srv/build area').first().waitFor()
    const { collection } = await call('ssh/metrics', { id })
    const input = { target, mount: '/run', sampledAt: collection.sampledAt }
    const hidden = await call(route, input)
    assert.equal(hidden.items.length, 0)
    assert.equal(hidden.status, 'unknown')
    await assign(admin, url, user.id, '读取运维目录', ['nodes.read', 'ssh.read', 'ops.read', 'ops.file_read'])
    await call(route, { ...input, sampledAt: input.sampledAt - 1 }, 409)
    const missing = await call(route, { ...input, mount: '/etc' })
    assert.equal(missing.items.length, 0)
    assert.equal(missing.status, 'unknown')
    // The new grant invalidates the previous workspace. Open the dialog
    // only after the re-authorized metrics page is mounted.
    await page.reload()
    await text(page, '/srv/build area').first().waitFor()
    const disk = text(page, '/run').and(page.locator('strong')).locator('../..')
    await button(disk, '占用归因').click()
    const modal = await settledDialog(page)
    await text(modal, '已用 960 KiB').waitFor()
    await text(modal, '已归因 640 KiB').waitFor()
    await text(modal, '未归因 320 KiB').waitFor()
    assert.equal(await modal.getByText('/run/ops').count(), 0)
    assert.equal(await modal.getByRole('button', { name: /删除|清理/ }).count(), 0)
    await noOverflow(page)
    await button(modal, '重新核对').click()
    await text(modal, '已归因 640 KiB').waitFor()
    await button(modal, '关闭').last().click()
    assert.equal((await host.control()).commands, 0)
    console.log('Mount attribution checks grant scope, stale samples, bounded evidence and desktop totals')
  }, ['services', 'logs', 'ops'], { viewport: { width: 1440, height: 900 } })
} finally { await browser.close() }
