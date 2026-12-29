import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { launch } from './runtime.mjs'
import { api, assign, button, field, noOverflow, settledDialog } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'
import { withSSHFixture } from './local-ssh.mjs'
import { peerServer } from './ops-broadcast.mjs'

const echo = /live line|Linux session-fixture|fixture-hidden|not-public/

async function checkReceipt(call, run, expected) {
  for (let attempt = 0; attempt < 60; attempt++) {
    const detail = await call('ops/detail', { id: run, revision: 0 })
    assert.equal(detail.outputHidden, true)
    assert.doesNotMatch(JSON.stringify(detail), echo)
    if (detail.summary.status !== 'running') {
      assert.equal(detail.summary.status, expected)
      return
    }
    await delay(250)
  }
  assert.fail('revoked broadcast did not settle')
}

async function revokeDuring(context, phase) {
  const { admin, page, host, user, url, runtime, call } = context
  const read = ['nodes.read', 'ops.read', 'ssh.read']
  // Keep receipt access and the other grant. Losing just one capability
  // must be sufficient, even after the live output has stopped polling.
  const commands = await assign(admin, url, user.id, '执行命令', [...read, 'ops.command'])
  const ssh = await assign(admin, url, user.id, '使用接入', [...read, 'ssh.use'])
  const grant = phase === 'finished' ? ssh : commands
  const root = join(runtime.root, 'terminal-peer')
  mkdirSync(root)
  await withSSHFixture(root, async peer => {
    await peerServer(context, peer)
    const counts = async () => [(await host.control()).commands, (await peer.control()).commands]
    const revoke = () => api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    if (phase === 'running') await host.control('hold')
    await page.goto(url + '/console/servers')
    await field(page, '选择 验证机房').check()
    await field(page, '选择 异地机房').check()
    const entry = button(page, '模拟终端')
    await entry.click()
    const dialog = await settledDialog(page, { name: /模拟终端/ })
    await button(dialog, '填入 kernel').click()
    const [preview] = await Promise.all([page.waitForResponse('**/ops/preview'), button(dialog, '预检广播').click()])
    const confirm = await settledDialog(page, { name: /开启命令会话/ })
    if (phase === 'review') {
      // The ticket exists before the binding is revoked. Neither that ticket
      // nor a fresh review of the same preview may start the command.
      const { id } = await preview.json()
      const { token } = await call('ops/review', { id })
      assert.ok(token)
      await revoke()
      await confirm.waitFor({ state: 'detached' })
      await call('ops/apply', { id, token }, 403)
      await call('ops/review', { id }, 403)
      assert.deepEqual(await counts(), [0, 0])
    } else {
      const [sent] = await Promise.all([page.waitForResponse('**/ops/apply'), button(confirm, '确认执行').click()])
      const run = (await sent.json()).runId
      assert.ok(run)
      const running = phase === 'running'
      if (running) await dialog.getByText(/live line one/).first().waitFor()
      else await dialog.getByRole('log', { name: '异地机房 命令输出' }).getByText(/Linux session-fixture/).waitFor()
      const expected = running ? [1, 0] : [1, 1]
      assert.deepEqual(await counts(), expected)
      await revoke()
      for (const [path, body] of [['session', { run, after: 0 }], ['stop', { run }]]) {
        const response = await call('ops/command/' + path, body, 403)
        assert.doesNotMatch(JSON.stringify(response), echo)
      }
      await checkReceipt(call, run, running ? 'blocked' : 'success')
      assert.deepEqual(await counts(), expected)
    }
    await dialog.waitFor({ state: 'detached' })
    await entry.waitFor({ state: 'hidden' })
    assert.equal(await page.getByText(echo).count(), 0)
    await noOverflow(page)
  })
}

const browser = await launch()
try {
  for (const phase of ['review', 'running', 'finished']) {
    await withConnectedServer(browser, 'ops', context => revokeDuring(context, phase),
      ['services', 'logs', 'ops'], { viewport: { width: 1536, height: 936 } })
    console.log('desktop server terminal: real execution grant revoked at', phase)
  }
} finally {
  await browser.close()
}
