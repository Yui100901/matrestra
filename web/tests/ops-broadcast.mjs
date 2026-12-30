import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { button, choose, field, noOverflow, settledDialog, text } from './live.mjs'
import { withSSHFixture } from './local-ssh.mjs'

// Evaluate in the browser. Disabled controls can use translucent text
// and backgrounds, so composite both over the actual terminal bar.
export function buttonContrast(el) {
  const rgb = value => value.match(/[\d.]+/g).map(Number)
  const over = ([r, g, b, a = 1], base) => [r, g, b].map((v, i) => v * a + base[i] * (1 - a))
  function luminance(channels) {
    const [r, g, b] = channels.map(v => v / 255).map(v => v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4)
    return 0.2126 * r + 0.7152 * g + 0.0722 * b
  }
  function surface(el) {
    if (!el) return [255, 255, 255]
    const color = rgb(getComputedStyle(el).backgroundColor)
    return color.length === 3 ? color : over(color, surface(el.parentElement))
  }
  const bg = surface(el)
  const ink = luminance(over(rgb(getComputedStyle(el).color), bg))
  const base = luminance(bg)
  return (Math.max(ink, base) + .05) / (Math.min(ink, base) + .05)
}

export async function peerServer({ call, change, user }, peer) {
  const node = await call('nodes/save', { change: { action: 'create', typeId: 'builtin.server', version: 1,
    name: '异地机房', endpoints: [{ label: '本地端点', host: '127.0.0.1', port: peer.port, transport: 'ssh', capabilities: [] }] } })
  const endpointId = (await call('nodes/detail', { id: node.id })).endpoints[0].id
  const key = await change('vault', { action: 'create', name: '第二台连接', purpose: 'connection' }, { value: peer.password })
  await change('vault', { action: 'attach', id: key.id, revision: key.revision,
    kind: 'connection', target: endpointId, memberId: user.id }, { value: '' })
  const ref = revision => ({ nodeId: node.id, nodeRevision: node.revision, revision })
  const config = { endpointId, credentialId: key.id, version: key.version, user: 'fixture', method: 'password' }
  const binding = await change('ssh', { ...ref(0), action: 'configure', config })
  const seen = await call('ssh/observe', ref(binding.revision))
  assert.equal(seen.binding.observed.fingerprint, peer.pin)
  await change('ssh', { ...ref(seen.binding.revision), action: 'trust', identity: seen.binding.observed })
  return node.id
}

export async function checkBroadcast(context) {
  const { page, url, host, target, runtime } = context
  const peerRoot = join(runtime.root, 'peer')
  mkdirSync(peerRoot)
  await withSSHFixture(peerRoot, async peer => {
    const other = await peerServer(context, peer)
    const ids = [target.nodeId, other]
    await page.goto(url + '/console/ops?nodes=' + ids.join(',') + '&kind=command')
    const input = field(page, '广播命令')
    await input.fill('kernel --forbidden')
    assert.ok(await button(page, '预检广播').isDisabled())
    await input.fill('clock utc')
    assert.ok(await button(page, '预检广播').isDisabled(), 'preset available on one host only')
    await input.fill('kern')
    await input.press('Tab')
    assert.equal(await input.inputValue(), 'kernel')
    const [check] = await Promise.all([page.waitForResponse('**/ops/preview'), input.press('Enter')])
    const proposal = await check.json()
    assert.deepEqual(proposal.targets.map(t => t.node), ids)
    assert.deepEqual(proposal.definition.batches, [1, 1])
    assert.equal(proposal.requiresConfirmation, true)
    const dialog = await settledDialog(page)
    assert.equal((await host.control()).commands, 1)
    assert.equal((await peer.control()).commands, 0)
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    await input.press('ArrowUp')
    assert.equal(await input.inputValue(), 'kernel')
    await input.press('Enter')
    await button(await settledDialog(page), '确认执行').click()
    const results = page.getByRole('region', { name: '逐台结果' })
    await text(results, '已完成 2 / 2 台').waitFor()
    assert.equal(await results.getByText(/Linux 6.5.2-fixture/).count(), 2)
    assert.equal(await results.getByText(/fixture-hidden|not-public/).count(), 0)
    assert.equal((await host.control()).commands, 2)
    assert.equal((await peer.control()).commands, 1)
    await field(results, '搜索执行结果').fill('异地机房')
    assert.equal(await results.getByText(/Linux 6.5.2-fixture/).count(), 1)
    await noOverflow(page)
    await choose(page, '接收目标', '验证机房 · ' + ids[0].slice(0, 6))
    const single = field(page, '单台命令输入')
    await single.fill('clock utc')
    const [next] = await Promise.all([page.waitForResponse('**/ops/preview'), single.press('Enter')])
    const one = await next.json()
    assert.deepEqual(one.definition.nodes, [target.nodeId])
    assert.deepEqual(one.definition.batches, [1])
    assert.equal(one.definition.preset, 'utc')
    await button(await settledDialog(page), '确认执行').click()
    await text(results, '已完成 1 / 1 台').waitFor()
    await results.getByText(/2026-12-26 UTC/).waitFor()
    assert.equal((await host.control()).commands, 3)
    assert.equal((await peer.control()).commands, 1)
    const run = new URL(page.url()).searchParams.get('run')
    await button(page, '按本次任务新建方案').click()
    assert.ok((await field(page, '方案名称').inputValue()).endsWith(' 副本'))
    await button(page, '取消').click()
    await button(page, '显示全部方案').click()
    await field(page, '搜索执行历史').fill(run)
    await choose(page, '筛选执行来源', '手动批次')
    await choose(page, '筛选运行结果', '成功')
    assert.equal(await page.getByRole('link', { name: '逐台结果', exact: true }).count(), 1)
    await button(page, '清除历史筛选').click()
    await noOverflow(page)
    console.log('Two pinned SSH fixtures, command broadcast, cancellation, per-host reply, reuse and receipt filtering passed')
  })
}
