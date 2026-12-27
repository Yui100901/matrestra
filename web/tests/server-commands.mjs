import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { api, assign, button, choose, field, member, noOverflow, settledDialog, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'

const options = { opsCommands: { clock: {
  args: ['/usr/bin/date'], timeoutSeconds: 3, description: '核对机房时钟',
  presets: [{ id: 'utc', label: '世界时', args: ['-u'] }],
} } }
const modules = ['services', 'logs', 'ops']
export async function checkHostCommands(browser, capture) {
  await withConnectedServer(browser, 'ops', async ({ admin, page, guest, host, user, reader, url, call, target, change, config, detail }) => {
    const nodeId = target.nodeId
    const query = { nodeId, page: 1 }
    const history = () => call('ops/host', query)
    const invoke = (change, status = 200, token = '') => call('ops/host/apply', { change, token }, status)
    await assign(admin, url, user.id, '只采集', ['ssh.read', 'ssh.collect'])
    const forged = { target, version: 'unset', command: 'kernel', requestId: randomUUID() }
    await call('ops/host', query, 403)
    await invoke(forged, 403)
    await page.goto(url + '/console/servers?server=' + nodeId)
    await button(page, '获取服务器信息').waitFor()
    assert.equal(await button(page, '运维命令').count(), 0)
    // Use the same registered endpoint from the first sample through command
    // dispatch. Neither a refresh nor a command should start another collection.
    await button(page, '获取服务器信息').click()
    await text(page, 'Example OS 22.04').waitFor()
    const observed = await detail()
    assert.equal(observed.collection.status, 'ready')
    assert.equal(observed.binding.trusted.fingerprint, host.pin)
    await invoke(forged, 403)
    const right = await assign(admin, url, user.id, '当前服务器运维', ['ops.read', 'ops.command', 'ssh.read', 'ssh.use'])
    const offer = await history()
    assert.equal(offer.commands.length, 4)
    assert.ok(!JSON.stringify(offer).includes('/usr/bin'))
    assert.deepEqual(offer.target, target)
    const action = { ...forged, version: offer.version }
    await api(guest, url, 'ops/host/apply', { change: action }, 403)
    await assign(admin, url, reader.id, '运维只读', ['ops.read'])
    assert.deepEqual((await api(guest, url, 'ops/host', query)).commands, [])
    await api(guest, url, 'ops/host/apply', { change: action }, 403)
    await invoke({ ...action, target: { ...target, nodeId: 'hidden' } }, 403)
    await invoke({ ...action, target: { ...target, revision: 77 } }, 409)
    await invoke({ ...action, command: 'unregistered' }, 400)
    await invoke({ ...action, preset: 'unregistered' }, 400)
    await invoke({ ...action, args: ['unregistered'] }, 400)
    const write = { ...action, command: 'clock', preset: 'utc' }
    await invoke(write, 403)
    assert.equal((await host.control()).commands, 0)

    const panel = page.getByRole('region', { name: '单机命令', exact: true })
    const receipt = page.getByRole('region', { name: '单机执行回执' })
    const errors = [], issued = []
    page.on('pageerror', e => errors.push(e.name))
    page.on('request', r => {
      if (r.url().endsWith('/ops/host/apply')) issued.push(r.postDataJSON().change)
    })
    const run = async () => {
      await choose(page, '已授权命令', 'kernel · 查看系统名称和内核版本')
      const [response] = await Promise.all([page.waitForResponse('**/api/v1/ops/host/apply'),
        button(panel, '运行只读命令').evaluate(el => { el.click(); el.click() })])
      assert.equal(response.status(), 200)
      const { runId } = await response.json()
      await page.waitForURL(u => u.searchParams.get('commandRun') === runId)
      return runId
    }
    await page.reload()
    await button(page, '运维命令').click()
    await host.control('hold')
    const first = await run()
    await text(receipt, '运行中').waitFor()
    assert.equal(issued.length, 1)
    assert.equal((await invoke(issued[0])).runId, first)
    await invoke({ ...issued[0], command: 'disk' }, 409)
    await host.control('resume')
    await text(receipt, '执行成功').waitFor()
    await text(receipt, '退出码 0').waitFor()
    assert.equal((await host.control()).uploads, 0)
    await receipt.getByText(/Linux 6.5.2-fixture/).waitFor()
    await receipt.getByText(/fixture note/).waitFor()
    assert.equal((await host.control()).commands, 1)
    assert.equal((await history()).runs[0].id, first)
    const firstData = await call('ops/detail', { id: first })
    assert.equal(firstData.summary.hostNode, nodeId)
    assert.ok(firstData.results[0].durationMs > 0)
    await text(receipt, `耗时 ${firstData.results[0].durationMs} 毫秒`).waitFor()
    assert.equal(firstData.host.address, observed.binding.address)
    assert.equal(firstData.host.user, observed.binding.user)
    assert.equal(firstData.host.fingerprint, observed.binding.trusted.fingerprint)
    assert.ok(firstData.results[0].output.includes(observed.sample.kernel))
    assert.equal(firstData.results[0].output, 'Linux 6.5.2-fixture\n[已脱敏]')
    assert.equal(firstData.results[0].stderr, 'fixture note\n[已脱敏]')
    assert.ok(!/fixture-hidden|not-public/.test(JSON.stringify(firstData)))
    await api(guest, url, 'ops/detail', { id: first }, 403)
    const audit = await api(guest, url, 'iam/audit/search', { field: 'cause', query: firstData.host.cause })
    assert.ok(audit.items.some(v => v.target === nodeId) && audit.items.some(v => v.target === first))
    for (const width of [320, 390, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      await noOverflow(page)
      if (capture) await capture(panel, width)
    }
    await page.reload()
    await text(receipt, '执行成功').waitFor()
    await receipt.getByRole('link', { name: '在分批运维查看' }).click()
    await page.getByText(/Linux 6.5.2-fixture/).first().waitFor()
    await page.getByRole('link', { name: '在服务器详情查看' }).click()
    await text(receipt, '执行成功').waitFor()
    await choose(page, '已授权命令', 'clock · 核对机房时钟')
    await choose(page, '命令参数组', '世界时')
    await button(panel, '核对运行影响').click()
    const review = await settledDialog(page)
    assert.equal(await field(review, '当前登录密码').count(), 0)
    await button(review, '取消').click()
    assert.equal((await host.control()).commands, 1)
    await button(panel, '核对运行影响').click()
    const [applied] = await Promise.all([page.waitForResponse('**/api/v1/ops/host/apply'),
      button(await settledDialog(page), '确认执行').click()])
    assert.equal(applied.status(), 200)
    await receipt.getByText(/2026-12-26 UTC/).waitFor()
    assert.equal((await host.control()).commands, 2)
    const uploads = (await host.control()).uploads
    assert.ok(uploads > 0)
    for (const [mode, expected] of [['nonzero', '退出码 7'], ['timeout', '已超时'], ['disconnect', '结果未知']]) {
      await host.control(mode)
      await run()
      await text(receipt, expected).waitFor()
    }
    const last = issued.at(-1)
    const lost = await invoke(last)
    await page.reload()
    await text(receipt, '结果未知').waitFor()
    assert.equal((await host.control()).commands, 5)
    assert.equal((await host.control()).uploads, uploads)
    const unconfirmed = (await call('ops/detail', { id: lost.runId })).results[0]
    assert.equal(unconfirmed.retryable, false)
    assert.equal(unconfirmed.output || '', '')
    assert.equal(unconfirmed.stderr || '', '')
    await host.control('resume')
    assert.equal((await host.control()).collections, 1)
    assert.deepEqual((await detail()).collection, observed.collection)
    const ticket = await call('ops/host/review', write)
    await change('ssh', { ...target, action: 'configure', config: { ...config, user: 'replacement' } })
    await invoke(write, 409, ticket.token)
    const replaced = await detail()
    assert.ok(!replaced.sample && !replaced.collection)
    assert.deepEqual((await call('ops/detail', { id: first })).host, firstData.host)
    await page.reload()
    await text(receipt, '这是之前的连接记录，当前主机或绑定已变化。').waitFor()
    assert.equal((await host.control()).commands, 5)
    assert.equal((await host.control()).uploads, uploads)
    await api(admin, url, 'iam/bindings/revoke', { id: right.id, revision: right.revision })
    await call('ops/detail', { id: first }, 403)
    await invoke(action, 403)
    await page.reload()
    await button(page, 'SSH 接入').waitFor()
    assert.equal(await button(page, '运维命令').count(), 0)
    assert.equal(await panel.count(), 0)
    const space = await api(admin, url, 'spaces', { slug: 'west', name: '西侧' })
    await api(admin, url, 'me/switch', { id: space.id })
    const west = await browser.newPage()
    const other = await member(admin, west, url, 'westops', '另一空间运维', 'west')
    await assign(admin, url, other.id, '西区维护', ['nodes.read', 'ssh.read', 'ssh.use', 'ops.read', 'ops.command'])
    await api(west, url, 'ops/detail', { id: first }, 403)
    await api(west, url, 'ops/host', query, 403)
    await api(west, url, 'ops/host/apply', { change: action }, 403)
    await west.close()
    assert.deepEqual(errors, [])
    console.log('Single-host allowlist, impact, duplicate clicks, receipts, disconnection, timeout, revocation and isolation passed')
  }, modules, options)
}
