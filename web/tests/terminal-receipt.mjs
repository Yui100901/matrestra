import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { assign, button, field, noOverflow, settledDialog } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'
import { withSSHFixture } from './local-ssh.mjs'
import { buttonContrast, peerServer } from './ops-broadcast.mjs'

// Lose the response only after a real commit. Neither an inconclusive read nor
// a successful lookup may trigger another preflight, review, or SSH command.
export async function checkLostReceipt(browser) {
  await withConnectedServer(browser, 'ops', async context => {
    const { admin, page, host, user, url, runtime } = context
    await assign(admin, url, user.id, '会话复核', ['nodes.read', 'ops.read', 'ops.command', 'ssh.read', 'ssh.use'])
    const root = join(runtime.root, 'terminal-receipt')
    mkdirSync(root)
    await withSSHFixture(root, async peer => {
      await peerServer(context, peer)
      const counts = async () => [(await host.control()).commands, (await peer.control()).commands]
      await page.goto(url + '/console/servers')
      await field(page, '选择 验证机房').check()
      await field(page, '选择 异地机房').check()
      await button(page, '模拟终端').click()
      const dialog = await settledDialog(page, { name: /模拟终端/ })
      const lookup = button(dialog, '核对本轮回执')
      const writes = []
      const runs = []
      page.on('request', r => {
        const part = new URL(r.url()).pathname.split('/ops/')[1]
        if (['preview', 'review', 'apply'].includes(part)) writes.push(part)
      })
      async function send(mode) {
        await button(dialog, '填入 kernel').click()
        const single = mode === 'wrong-id'
        const [preview] = await Promise.all([
          page.waitForResponse('**/ops/preview'), button(dialog, single ? '预检单台命令' : '预检广播').click(),
        ])
        const plan = await preview.json()
        const review = await settledDialog(page, { name: /开启命令会话|发送本轮命令/ })
        await page.route('**/ops/apply', async route => {
          if (mode === 'before') return route.fulfill({ status: 503, body: 'unavailable' })
          const reply = await route.fetch()
          assert.equal(reply.status(), 200)
          const receipt = await reply.json()
          runs.push(receipt.runId)
          if (single) return route.fulfill({ response: reply, json: { ...receipt, runId: runs[0] } })
          await route.abort('connectionreset')
        }, { times: 1 })
        await button(review, '确认执行').click()
        await lookup.waitFor({ timeout: 8000 })
        await review.waitFor({ state: 'hidden' })
        assert.equal(await field(dialog, single ? '单台命令输入' : '广播命令').isDisabled(), true)
        assert.match(plan.expectedRunId, /^[A-Z2-7]{26}$/)
        if (mode !== 'before') assert.equal(plan.expectedRunId, runs.at(-1))
        await dialog.getByText(plan.expectedRunId, { exact: true }).waitFor()
        return plan.expectedRunId
      }
      const original = await send('lost')
      const recipient = button(dialog, '只发给 异地机房')
      assert.equal(await recipient.isDisabled(), true)
      const contrast = await recipient.evaluate(buttonContrast)
      assert.ok(contrast >= 4.5, 'disabled recipient button contrast ' + contrast)
      await page.route('**/ops/detail', route => route.fulfill({ status: 403, json: { code: 'permission_denied' } }), { times: 1 })
      await lookup.click()
      await dialog.getByText(/暂时无法核对本轮回执/).waitFor()
      assert.equal(await field(dialog, '广播命令').isDisabled(), true)
      for (const change of [
        d => { d.outputHidden = true },
        d => { d.targets[0].nodeRevision++ },
        d => { d.targets[1].bindingRevision++ },
        d => { d.targets[0].credentialVersion++ },
        d => { d.targets[0].batch++ },
        d => { d.summary.session = 'other' },
        d => { d.summary.member = 'other' },
        d => { d.definition.command = 'other' },
        d => { d.definition.kind = 'file' },
        d => { d.definition.nodes.reverse() },
      ]) {
        let hidden = false
        await page.route('**/ops/detail', async route => {
          assert.equal(route.request().postDataJSON().id, original)
          const response = await route.fetch()
          const detail = await response.json()
          change(detail)
          hidden = !!detail.outputHidden
          await route.fulfill({ response, json: detail })
        }, { times: 1 })
        await Promise.all([page.waitForResponse('**/ops/detail'), lookup.click()])
        await dialog.getByText(hidden ? /暂时无法核对本轮回执/ : /回执与本轮预检不一致/).waitFor()
        assert.equal(await dialog.getByText(/Linux session-fixture/).count(), 0)
        assert.equal(await field(dialog, '广播命令').isDisabled(), true)
        assert.equal(await button(dialog, '只发给 异地机房').isDisabled(), true)
      }
      await lookup.click()
      await lookup.waitFor({ state: 'hidden' })
      const first = dialog.getByRole('log', { name: '验证机房 命令输出' })
      const second = dialog.getByRole('log', { name: '异地机房 命令输出' })
      for (const screen of [first, second]) await screen.getByText(/Linux session-fixture/).waitFor()
      assert.deepEqual(await counts(), [1, 1])
      assert.deepEqual(writes, ['preview', 'review', 'apply'])
      await button(dialog, '只发给 异地机房').click()
      const again = await send('wrong-id')
      assert.notEqual(again, original)
      assert.equal(await dialog.getByText(/Linux session-fixture/).count(), 0)
      await second.getByText('本轮待核对').waitFor()
      await lookup.click()
      await first.getByText('本轮未发送').waitFor()
      await second.getByText(/Linux session-fixture/).waitFor()
      assert.deepEqual(await counts(), [1, 2])
      await button(dialog, '全部目标（2）').click()
      const missing = await send('before')
      assert.ok(!runs.includes(missing))
      await lookup.click()
      await dialog.getByText(/暂时无法核对本轮回执/).waitFor()
      await button(dialog, '刷新状态').click()
      assert.ok(await lookup.isVisible())
      assert.equal(await field(dialog, '广播命令').isDisabled(), true)
      assert.deepEqual(writes, Array(3).fill(['preview', 'review', 'apply']).flat())
      assert.deepEqual(await counts(), [1, 2])
      await noOverflow(page)
    })
  }, ['services', 'logs', 'ops'], { viewport: { width: 1440, height: 900 } })
  console.log('Terminal receipts: lost response, denied and stale lookup, wrong run and missing submission passed')
}
