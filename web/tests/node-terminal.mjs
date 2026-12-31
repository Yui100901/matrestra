// Two outbound processes, one pinned loopback SSH fixture. Only the
// fixture returns canned command output. There is no shell on the agent.
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { join } from 'node:path'
import { withConnectedServer } from './connected-server.mjs'
import { commands } from './commerce.mjs'
import { assign, button, choose, field, noOverflow, text } from './live.mjs'
import { launch } from './runtime.mjs'

const browser = await launch()
try {
  await withConnectedServer(browser, 'complete', async ({ admin, page, user, url, call, change, detail, host, target, runtime }) => {
    await assign(admin, url, user.id, '终端诊断', ['ssh.read', 'ssh.use', 'identity.read', 'identity.enroll', 'identity.revoke', 'ops.read', 'ops.command', 'platform.audit'])
    const peer = await call('nodes/save', { change: { action: 'create', typeId: 'builtin.server', version: 1,
      name: '仅出站', endpoints: [] } })
    const bin = join(runtime.root, 'matrestra-node')
    execFileSync('go', ['build', '-o', bin, './cmd/matrestra-node'], { cwd: '..' })
    const { space } = await call('me')
    const active = []
    const start = async (nodeId, nodeRevision) => {
      const args = ['--state', join(runtime.root, 'node-' + nodeId)]
      const publicKey = execFileSync(bin, ['init', ...args, '--origin', runtime.origin, '--ca', join(runtime.root, 'server.pem')],
        { encoding: 'utf8' }).split(/\s+/)[1]
      const invite = await commands(page, url, user.password)('devices', { action: 'enroll', nodeId, nodeRevision, publicKey, minutes: 5, revision: 0 })
      execFileSync(bin, ['enroll', ...args, '--space', space.id, '--type', 'builtin.server', '--key-version', '1', '--capability', '1'],
        { input: invite.code, stdio: 'pipe' })
      const child = spawn(bin, ['run', ...args, '--diagnostics'], { stdio: ['ignore', 'pipe', 'ignore'] })
      const exit = once(child, 'exit')
      const stop = async () => { child.kill('SIGTERM'); await exit }
      active.push(stop)
      await Promise.race([once(child.stdout, 'data'), exit.then(() => { throw new Error('early exit') })])
      return stop
    }
    try {
      const stopDual = await start(target.nodeId, target.nodeRevision)
      const stop = await start(peer.id, peer.revision)
      const devices = await call('devices')
      assert.ok(devices.length === 2 && devices.every(v => v.agentDiagnostics && v.online))
      await page.setViewportSize({ width: 1366, height: 900 })
      await page.goto(url + '/console/servers')
      await field(page, '选择 验证机房').check()
      await field(page, '选择 仅出站').check()
      await page.getByRole('link', { name: '群体控制', exact: true }).waitFor()
      await button(page, '模拟终端').click()
      const dialog = page.getByRole('dialog', { name: '模拟终端' })
      await text(dialog, '系统版本').click()
      assert.ok(await button(dialog, '预检广播').isDisabled(), 'dual channel needs an explicit selection')
      await choose(page, '验证机房 接入通道', 'SSH')
      await button(dialog, '预检广播').click()
      await button(dialog, '确认执行 2 台').waitFor()
      assert.equal((await host.control()).commands, 0)
      await noOverflow(page)
      let accepted = 0
      await page.route('**/ops/diagnostic/apply', async route => {
        const response = await route.fetch()
        if (response.ok()) accepted++
        await route.abort()
      }, { times: 1 })
      await button(dialog, '确认执行 2 台').click()
      await dialog.getByText(/提交结果不明/).waitFor()
      const auditLink = dialog.getByRole('link', { name: '查看批次审计' })
      assert.equal(await auditLink.count(), 0)
      assert.equal(accepted, 1)
      await button(dialog, '核对批次回执').click()
      await dialog.getByText(/成功 2 台/).waitFor({ timeout: 30000 })
      await dialog.getByText(/Linux 6.5.2-fixture/).waitFor()
      await dialog.getByText(/linux [0-9]+\./).waitFor()
      assert.equal(await dialog.getByText(/fixture-hidden|not-public/).count(), 0)
      assert.equal((await host.control()).commands, 1)
      const [audit] = await Promise.all([page.waitForEvent('popup'), auditLink.click()])
      try {
        await audit.getByRole('article', { name: 'ops.diagnostic.accept', exact: true }).waitFor()
        for (const channel of ['agent', 'ssh']) {
          const success = audit.getByRole('article', { name: 'ops.diagnostic.' + channel + '.success', exact: true })
          assert.equal(await success.count(), 1)
        }
        const id = new URL(audit.url()).searchParams.get('cause')
        assert.ok(id && (await dialog.innerText()).includes(id))
      } finally {
        await audit.close()
      }
      await button(dialog, '核对本机回执').first().click()
      await page.setViewportSize({ width: 320, height: 850 })
      await noOverflow(page)
      await button(dialog, '重新选择').click()
      await choose(page, '验证机房 接入通道', '节点代理')
      await button(dialog, '只发本机').first().click()
      await button(dialog, '确认执行 1 台').click()
      await dialog.getByText(/成功 1 台/).waitFor({ timeout: 30000 })
      assert.equal((await host.control()).commands, 1)
      await button(dialog, '重新选择').click()
      await button(dialog, '最近回执').first().click()
      await dialog.getByText(/本人最近 10 条回执/).waitFor()
      assert.equal(await button(dialog, '核对本机回执').count(), 2)
      await noOverflow(page)
      await button(dialog, '重新选择').click()
      await stop()
      await button(dialog, '预检广播').click()
      await text(dialog, '离线').waitFor()
      await button(dialog, '确认执行 1 台').click()
      await dialog.getByText(/成功 1 台/).waitFor({ timeout: 30000 })
      await text(dialog, '离线').waitFor()
      assert.equal((await host.control()).commands, 1)
      // Withdraw the agent on the dual-channel asset. Returning to the
      // original pinned SSH path is a separate deliberate operation.
      await stopDual()
      const current = async () => (await call('devices')).find(d => d.node.id === target.nodeId)
      const stopped = await current()
      assert.ok(!stopped.online && stopped.agentLastSeen > 0)
      await change('devices', { action: 'revoke', nodeId: target.nodeId, nodeRevision: target.nodeRevision, revision: stopped.revision })
      const revoked = await current()
      assert.ok(revoked.state === 'revoked' && !revoked.online && revoked.id === stopped.id)
      const assets = await call('nodes/servers')
      assert.ok(assets.length === 2 && assets.filter(v => v.id === target.nodeId).length === 1)
      const { binding } = await detail()
      assert.equal(binding.revision, target.revision)
      assert.equal(binding.trusted.fingerprint, host.pin)
      assert.equal((await call('ssh/probe', target)).status, 'connected')
      assert.equal((await host.control()).commands, 1)
      console.log('Passed mixed diagnostics, lost acceptance, batch audit, per-node receipts, offline, narrow views and SSH after withdrawal')
    } finally {
      await Promise.all(active.map(stop => stop()))
    }
  }, ['services', 'logs', 'ops', 'identity', 'https'], { devices: true })
} finally {
  await browser.close()
}
