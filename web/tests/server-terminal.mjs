import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { launch } from './runtime.mjs'
import { assign, button, field, noOverflow, settledDialog, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'
import { withSSHFixture } from './local-ssh.mjs'
import { peerServer } from './ops-broadcast.mjs'
import { checkLostReceipt } from './terminal-receipt.mjs'

const browser = await launch()
try {
  await withConnectedServer(browser, 'ops', async context => {
    const { admin, page, guest, host, user, target, url, call, runtime } = context
    await assign(admin, url, user.id, '会话命令', ['nodes.read', 'ops.read', 'ops.command', 'ssh.read', 'ssh.use'])
    const root = join(runtime.root, 'terminal-peer')
    mkdirSync(root)
    await withSSHFixture(root, async peer => {
      const second = await peerServer(context, peer)
      const ids = [target.nodeId, second]
      const inventory = url + '/console/servers'
      const counts = async () => [(await host.control()).commands, (await peer.control()).commands]
      async function searchTerminal(actor, visible) {
        await button(actor, '全局搜索').click()
        const search = actor.getByRole('dialog', { name: '全局搜索' })
        const query = field(search, '查找资源和功能')
        await query.waitFor()
        const kind = field(search, '搜索类型')
        if (await kind.count()) await kind.selectOption('menu')
        for (const term of ['模拟终端', '广播命令']) {
          await query.fill(term)
          const results = search.getByRole('option').filter({ hasText: '服务器管理' })
          if (visible) await results.waitFor()
          else await text(search, '没有匹配结果，请调整关键词或类型。').waitFor()
          assert.equal(await results.count(), visible ? 1 : 0)
        }
        await query.press('Escape')
        await search.waitFor({ state: 'hidden' })
      }
      await guest.goto(inventory)
      await text(guest, '验证机房').first().waitFor()
      assert.equal(await button(guest, '模拟终端').count(), 0)
      await searchTerminal(guest, false)
      await page.goto(inventory)
      const open = button(page, '模拟终端')
      await open.waitFor()
      await searchTerminal(page, true)
      assert.ok(await open.isDisabled())
      const first = field(page, '选择 验证机房')
      await first.check()
      await field(page, '选择 异地机房').check()
      await open.click()
      const dialog = await settledDialog(page, { name: /模拟终端/ })
      const input = field(dialog, '广播命令')
      await button(dialog, '填入 kernel').click()
      assert.equal(await input.inputValue(), 'kernel')
      await input.fill('kernel --forbidden')
      assert.ok(await button(dialog, '预检广播').isDisabled())
      await input.fill('clock utc')
      assert.ok(await button(dialog, '预检广播').isDisabled())
      assert.deepEqual(await counts(), [0, 0])
      // A changed inventory snapshot must not open a confirmation.
      await page.route('**/ops/preview', async route => {
        const response = await route.fetch()
        const json = await response.json()
        json.targets[0].nodeRevision++
        await route.fulfill({ response, json })
      }, { times: 1 })
      await button(dialog, '填入 kernel').click()
      await input.press('Enter')
      await dialog.getByText(/预检的目标、修订或命令已变化/).waitFor()
      assert.equal(await page.getByRole('dialog').count(), 1)
      await button(dialog, '填入 kernel').click()
      const [check] = await Promise.all([page.waitForResponse('**/ops/preview'), button(dialog, '预检广播').click()])
      const proposal = await check.json()
      assert.deepEqual(proposal.targets.map(v => v.node), ids)
      assert.deepEqual(proposal.definition.batches, [1, 1])
      const review = await settledDialog(page, { name: /开启命令会话/ })
      await button(review, '取消').click()
      await review.waitFor({ state: 'hidden' })
      await input.press('ArrowUp')
      assert.equal(await input.inputValue(), 'kernel')
      assert.deepEqual(await counts(), [0, 0])
      await input.press('Enter')
      await settledDialog(page, { name: /开启命令会话/ })
      const [sent] = await Promise.all([page.waitForResponse('**/ops/apply'), button(review, '确认执行').click()])
      const run = (await sent.json()).runId
      assert.ok(run)
      for (const name of ['验证机房', '异地机房']) {
        const output = dialog.getByRole('log', { name: name + ' 命令输出' })
        await output.getByText(/Linux session-fixture/).waitFor()
        assert.equal(await output.getByText(/fixture-hidden|not-public/).count(), 0)
      }
      assert.deepEqual(await counts(), [1, 1])
      await noOverflow(page)
      assert.equal(page.url(), inventory)
      await button(dialog, '只发给 异地机房').click()
      await text(dialog, '单独发送至 异地机房').waitFor()
      await button(dialog, '填入 kernel').click()
      await button(dialog, '预检单台命令').click()
      const again = await settledDialog(page, { name: /发送本轮命令/ })
      const [next] = await Promise.all([page.waitForResponse('**/ops/apply'), button(again, '确认执行').click()])
      const follow = (await next.json()).runId
      await dialog.getByText(/会话记录 · 最近 2 轮/).click()
      await text(dialog, '本轮未发送').waitFor()
      await dialog.getByRole('log', { name: '异地机房 命令输出' }).getByText(/Linux session-fixture/).waitFor()
      assert.deepEqual(await counts(), [1, 2])
      const info = await call('ops/command/session', { run: follow, after: 0 })
      assert.equal(info.session, run)
      assert.deepEqual(info.targets.map(v => v.node), [second])
      await button(dialog, '全部目标（2）').click()
      await input.waitFor()
      assert.equal(await input.inputValue(), '')
      // A slow second host must not block a separately confirmed command to
      // the first one. Neither another broadcast nor a send to the busy host
      // may become available, including after switching the visible round.
      await peer.control('hold')
      await button(dialog, '填入 kernel').click()
      await button(dialog, '预检广播').click()
      const third = await settledDialog(page, { name: /发送本轮命令/ })
      const [broadcast] = await Promise.all([page.waitForResponse('**/ops/apply'), button(third, '确认执行').click()])
      const pending = (await broadcast.json()).runId
      const peerOutput = dialog.getByRole('log', { name: '异地机房 命令输出' })
      await peerOutput.getByText(/live line one/).waitFor()
      await dialog.getByText(/1 台可单独续发/).waitFor()
      assert.ok(await input.isDisabled())
      await button(dialog, '只发给 异地机房').click()
      const single = field(dialog, '单台命令输入')
      assert.ok(await single.isDisabled())
      await button(dialog, '只发给 验证机房').click()
      await button(dialog, '填入 kernel').click()
      await button(dialog, '预检单台命令').click()
      const fourth = await settledDialog(page, { name: /发送本轮命令/ })
      const [extra] = await Promise.all([page.waitForResponse('**/ops/apply'), button(fourth, '确认执行').click()])
      const extraRun = (await extra.json()).runId
      const extraInfo = await call('ops/command/session', { run: extraRun, after: 0 })
      assert.equal(extraInfo.session, run)
      assert.deepEqual(extraInfo.targets.map(v => v.node), [ids[0]])
      assert.ok(extraInfo.busy.some(v => v.node === second && v.run === pending))
      const back = button(dialog, '查看 异地机房 正在执行的轮次')
      await back.waitFor()
      await button(dialog, '全部目标（2）').click()
      assert.ok(await input.isDisabled())
      await back.click()
      await peerOutput.getByText(/live line one/).waitFor()
      await button(dialog, '停止本轮').click()
      await peerOutput.getByText(/已停止/).waitFor()
      await peer.control('resume')
      await button(dialog, '填入 kernel').click()
      assert.equal(await input.inputValue(), 'kernel')
      assert.deepEqual(await counts(), [3, 3])
      assert.equal((await call('ops/command/session', { run: extraRun, after: 0 })).status, 'success')
      assert.equal(await dialog.getByText(/fixture-hidden|not-public/).count(), 0)
      await noOverflow(page)
      await page.route('**/ops/command/session', route => route.fulfill({
        status: 403, json: { error: 'permission_denied' },
      }), { times: 1 })
      await button(dialog, '刷新状态').click()
      await dialog.getByText(/当前无法核实会话权限或回执/).waitFor()
      assert.equal(await dialog.getByText(/Linux session-fixture/).count(), 0)
      assert.ok(await input.isDisabled())
      assert.deepEqual(await counts(), [3, 3])
      await page.keyboard.press('Escape')
      await dialog.waitFor({ state: 'hidden' })
      assert.ok(await first.isChecked())
      assert.equal(page.url(), inventory)
      await noOverflow(page)
    })
  }, ['services','logs','ops'], { viewport: { width: 1440, height: 900 } })
  console.log('desktop inventory terminal: permissions, stale preview, cancellation, broadcast, single recipient and overlapping rounds passed')
  await checkLostReceipt(browser)
} finally {
  await browser.close()
}
