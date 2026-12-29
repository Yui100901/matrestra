import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { launch } from './runtime.mjs'
import { assign, button, field, noOverflow, settledDialog, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'
import { withSSHFixture } from './local-ssh.mjs'
import { peerServer } from './ops-broadcast.mjs'

// The terminal bar has pale text on a dark surface. A stop button paints
// its own light surface and must remain readable against that background.
function buttonContrast(el) {
  const luminance = color => {
    const [r, g, b] = color.match(/[\d.]+/g).slice(0, 3).map(v => Number(v) / 255)
      .map(v => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
  }
  const style = getComputedStyle(el)
  const ink = luminance(style.color), surface = luminance(style.backgroundColor)
  return (Math.max(ink, surface) + 0.05) / (Math.min(ink, surface) + 0.05)
}

const browser = await launch()
try {
  await withConnectedServer(browser, 'ops', async context => {
    const { admin, page, host, user, target, url, call, runtime } = context
    await assign(admin, url, user.id, '会话命令', ['nodes.read', 'ops.read', 'ops.command', 'ssh.read', 'ssh.use'])
    const root = join(runtime.root, 'session-peer')
    mkdirSync(root)
    await withSSHFixture(root, async peer => {
      const second = await peerServer(context, peer)
      const ids = [target.nodeId, second]
      await host.control('hold')
      await page.goto(url + '/console/ops?nodes=' + ids.join(',') + '&kind=command')
      await field(page, '命令会话').click()
      const input = field(page, '广播命令')
      await input.fill('kernel --never-use-arbitrary-args')
      assert.ok(await button(page, '预检广播').isDisabled())
      await input.fill('kernel')
      await button(page, '预检广播').click()
      const review = await settledDialog(page)
      assert.equal((await host.control()).commands, 0)
      const [first] = await Promise.all([page.waitForResponse('**/ops/apply'), button(review, '确认执行').click()])
      const run = (await first.json()).runId
      const session = page.getByRole('region', { name: '命令会话', exact: true })
      await session.getByText(/live line one/).first().waitFor()
      await session.getByText(/live line two/).first().waitFor()
      assert.equal(await session.getByText(/fixture-hidden|not-public/).count(), 0)
      const result = await call('ops/command/session', { run, after: 0 })
      assert.ok(result.echo.length > 0)
      assert.ok(!JSON.stringify(result).includes('fixture-hidden'))
      assert.ok(!JSON.stringify(result).includes('not-public'))
      assert.deepEqual(result.busy.map(v => v.node), ids)
      // Stop only the queued peer. The active machine keeps running and the
      // peer becomes available for an independent reviewed command.
      const peerPane = text(session, '异地机房').locator('..')
      await button(peerPane, '停止本机').click()
      await session.getByText(/1 台可单独续发/).waitFor()
      await session.getByText(/就绪仅指本会话，其他任务仍可能在运行/).waitFor()
      assert.equal(await field(session, '广播命令').count(), 0)
      await button(session, '异地机房 · ' + second.slice(0, 6)).click()
      await field(session, '单台命令输入').fill('kernel')
      assert.equal(await button(session,'预检单台命令').isEnabled(), true)
      await button(session, '全部目标（2）').click()
      await button(session, '停止全部').click()
      await text(session, '已停止').first().waitFor()
      await field(session, '广播命令').waitFor()
      assert.equal(await session.count(), 1)
      assert.equal(await button(session, '停止全部').count(), 0)
      assert.equal((await host.control()).commands, 1)
      assert.equal((await peer.control()).commands, 0)
      const final = await call('ops/command/session', { run, after: result.after })
      assert.equal(final.status, 'stopped')
      assert.deepEqual(final.targets.map(t => t.status), ['stopped', 'stopped'])
      await noOverflow(page)
      await host.control('resume')
      await button(session, '异地机房 · ' + second.slice(0, 6)).click()
      await field(session, '单台命令输入').fill('kernel')
      await button(session, '预检单台命令').click()
      const next = await settledDialog(page)
      const [sent] = await Promise.all([page.waitForResponse('**/ops/apply'), button(next, '确认执行').click()])
      const single = (await sent.json()).runId
      assert.ok(single)
      assert.notEqual(single, run)
      await page.waitForURL(u => u.searchParams.get('run') === single)
      const results = page.getByRole('region', { name: '逐台结果' })
      // The stopped two-host run may still be on screen when apply returns.
      // It contains the same fixture output as the new single-host receipt.
      await text(results, '已完成 1 / 1 台').waitFor()
      await results.getByText(/Linux session-fixture/).first().waitFor()
      assert.equal((await host.control()).commands, 1)
      assert.equal((await peer.control()).commands, 1)
      const one = await call('ops/command/session', { run: single, after: 0 })
      assert.equal(one.session, run)
      assert.deepEqual(one.targets.map(t => t.node), [second])
      assert.deepEqual(one.definition.nodes, ids)
      await page.reload()
      await session.getByText(/会话记录 · 最近 2 轮/).click()
      assert.equal(await session.getByRole('link', { name: '查看回执' }).count(), 1)
      await button(session, '全部目标（2）').click()
      await field(session, '广播命令').fill('kernel')
      await button(session, '预检广播').click()
      const broadcast = await settledDialog(page)
      const [sentAll] = await Promise.all([page.waitForResponse('**/ops/apply'), button(broadcast, '确认执行').click()])
      const followUp = (await sentAll.json()).runId
      assert.ok(followUp && followUp !== single && followUp !== run)
      await page.waitForURL(u => u.searchParams.get('run') === followUp)
      await text(results, '已完成 2 / 2 台').waitFor()
      assert.equal((await host.control()).commands, 2)
      assert.equal((await peer.control()).commands, 2)
      assert.equal(await page.getByText(/fixture-hidden|not-public/).count(), 0)
      await noOverflow(page)
      // Two independent sessions target the same trusted receiver. Stopping
      // the waiting one must not send another command or stop its predecessor.
      const enqueue = async () => {
        const definition = { name: '排队核对', kind: 'command', nodes: [target.nodeId], command: 'kernel', threshold: 1, batches: [1] }
        const { id } = await call('ops/preview', { action: 'run', session: 'new', requestId: randomUUID(), definition })
        const { token } = await call('ops/review', { id })
        return (await call('ops/apply', { id, token })).runId
      }
      await host.control('hold')
      const owner = await enqueue()
      const waiting = await enqueue()
      await page.goto(url + '/console/ops?run=' + waiting)
      await text(session, '本批排队中').waitFor()
      await session.getByText(/派发前会重新核对权限/).waitFor()
      const queued = await call('ops/command/session', { run: waiting, after: 0 })
      assert.equal(queued.queued, true)
      assert.equal(queued.echo.length, 0)
      assert.ok(!JSON.stringify(queued).includes(owner))
      const stopWaiting = button(session, '停止本机')
      const contrast = await stopWaiting.evaluate(buttonContrast)
      assert.ok(contrast >= 4.5, 'stop button contrast ' + contrast)
      const [stopped] = await Promise.all([page.waitForResponse('**/ops/command/stop'), stopWaiting.click()])
      assert.equal((await stopped.json()).accepted, 1)
      assert.equal((await call('ops/command/session', { run: owner, after: 0 })).status, 'running')
      assert.equal((await call('ops/command/stop', { run: owner })).accepted, 1)
      await text(session, '已停止').first().waitFor()
      assert.equal((await host.control()).commands, 3)
      await noOverflow(page)
      console.log('Command session streams, stops, resumes and cancels a separate queued round')
    })
  }, ['services', 'logs', 'ops'], { viewport: { width: 1440, height: 900 } })
} finally { await browser.close() }
