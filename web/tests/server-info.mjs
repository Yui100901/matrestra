import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'
import { api, assign, button, member, noOverflow, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'

export async function checkServerInfo(browser, capture) {
  await withConnectedServer(browser, 'ssh', async ({ admin, page, guest, host, user, url, call, change, target, config, detail, link }) => {
    const rights = () => assign(admin, url, user.id, '本次信息采集', ['ssh.read', 'ssh.collect'])
    const ref = { id: target.nodeId }
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    const panel = page.getByRole('region', { name: '服务器信息' })
    const collect = (status = 200) => call('ssh/collect', target, status)
    await collect(403)
    const grant = await rights()
    await page.goto(link)
    await button(panel, '获取服务器信息').waitFor()
    await page.reload()
    await button(panel, '获取服务器信息').waitFor()
    await call('ssh/collect', { ...target, command: 'custom' }, 400)
    await call('ssh/collect', { ...target, revision: target.revision + 1 }, 409)
    assert.equal((await host.control()).channels, 0)
    assert.equal((await detail()).collection, undefined)
    const waitForCount = async count => {
      for (let i = 0; i < 160; i++) {
        if ((await host.control()).collections === count) return
        await delay(50)
      }
      assert.fail('expected fixture collection count ' + count)
    }
    await host.control('hold')
    const complete = page.waitForResponse('**/api/v1/ssh/collect')
    await button(panel, '获取服务器信息').click()
    await waitForCount(1)
    await text(panel, '正在采集服务器信息…').waitFor()
    const joining = await collect()
    assert.equal(joining.status, 'running')
    assert.equal((await host.control()).channels, 1)
    await host.control('resume')
    const first = await (await complete).json()
    assert.equal(first.status, 'ready')
    assert.equal(first.attemptedAt, joining.attemptedAt)
    assert.equal(first.expiresAt - first.sampledAt, 300000)
    for (const label of ['Example OS 22.04', '25.00%', '0.00 / 2.35 / 3.20', '4 GiB', '/srv/build area', '总量 8 TiB', '可用 1 MiB']) {
      await text(panel, label).waitFor()
    }
    const initial = await detail()
    assert.equal(initial.sample.cpus, 8)
    assert.deepEqual(initial.collection, first)
    assert.equal(initial.probeStatus, 'connected')
    const [row] = await call('ssh/statuses')
    assert.deepEqual(row.collection, first)
    assert.equal(row.sample, undefined)
    assert.equal((await api(guest, url, 'ssh/statuses'))[0].collection, undefined)
    const hidden = await api(guest, url, 'ssh/detail', ref)
    assert.ok(!hidden.sample && !hidden.collection)
    await api(guest, url, 'ssh/collect', target, 403)
    for (const width of [320, 390, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      await noOverflow(page)
      if (capture) await capture(panel, width)
    }
    await page.clock.setFixedTime(new Date(first.expiresAt + 1000))
    for (const path of ['ssh', 'nodes']) {
      await page.goto(url + '/console/' + path)
      await page.getByText(/最近成功 · .*已过期/).waitFor()
      await noOverflow(page)
    }
    await page.goto(link)
    await panel.getByText(/最近成功 · .*已过期/).waitFor()
    assert.equal((await host.control()).collections, 1)
    await page.clock.setFixedTime(new Date())
    const refresh = async (mode, status) => {
      await host.control(mode)
      await button(panel, '刷新服务器信息').waitFor()
      const [r] = await Promise.all([page.waitForResponse('**/api/v1/ssh/collect'), button(panel, '刷新服务器信息').click()])
      const result = await r.json()
      assert.equal(result.status, status)
      assert.deepEqual((await detail()).collection, result)
      assert.equal((await detail()).probeStatus, 'connected')
      return result
    }
    assert.equal((await refresh('unsupported', 'unsupported')).sampledAt, first.sampledAt)
    await text(panel, '目前仅支持 Linux。').waitFor()
    await text(panel, '25.00%').waitFor()
    assert.equal((await refresh('timeout', 'timeout')).sampledAt, first.sampledAt)
    await text(panel, '采集超时，请检查网络或挂载点是否可用。').waitFor()
    assert.deepEqual((await detail()).sample, initial.sample)
    const partial = await refresh('partial', 'partial')
    assert.ok(partial.sampledAt > first.sampledAt)
    await text(panel, '部分读数缺失，已保留可用数据').waitFor()
    assert.equal((await detail()).sample.cpuPercent, undefined)
    assert.equal((await detail()).sample.memoryBytes, 16 * 2 ** 30)
    await refresh('resume', 'ready')
    const audit = await api(guest, url, 'iam/audit/search', { query: target.nodeId })
    assert.ok(JSON.stringify(audit.items).includes('ssh.collect_result'))
    assert.ok(![host.password, 'Example OS'].some(s => JSON.stringify(audit).includes(s)))

    // A revoked or replaced operation may not publish a response.
    await host.control('hold')
    const count = (await host.control()).collections
    const revoked = collect(403)
    await waitForCount(count + 1)
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await host.control('resume')
    await revoked
    assert.ok(!(await detail()).collection)
    await page.reload()
    await text(page, 'SSH 接入').waitFor()
    assert.equal(await panel.count(), 0)
    await assign(admin, url, user.id, '重新授权采集', ['ssh.read', 'ssh.collect'])
    await host.control('hold')
    const late = collect(409)
    await waitForCount(count + 2)
    const next = await change('ssh', { ...target, action: 'configure', config: { ...config, user: 'replacement' } })
    await host.control('resume')
    await late
    assert.ok(!(await detail()).sample && !(await detail()).collection)
    assert.equal((await call('ssh/statuses'))[0].collection, undefined)
    const back = await change('ssh', { ...target, revision: next.revision, action: 'configure', config })
    const live = { ...target, revision: back.revision }
    await call('ssh/collect', live, 409)
    assert.equal((await call('ssh/probe', live)).status, 'connected')
    assert.equal((await call('ssh/collect', live)).status, 'ready')
    const rotated = await host.control('rotate')
    await call('ssh/collect', live, 409)
    assert.equal((await host.control()).attempts, rotated.attempts)
    assert.equal((await detail()).binding.state, 'changed')
    assert.ok(!(await detail()).sample && !(await detail()).collection)

    const space = await api(admin, url, 'spaces', { slug: 'west', name: '西区' })
    await api(admin, url, 'me/switch', { id: space.id })
    const west = await browser.newPage()
    const other = await member(admin, west, url, 'westsampler', '异区采集', 'west')
    await assign(admin, url, other.id, '西区采集', ['nodes.read', 'ssh.read', 'ssh.collect', 'vault.use'])
    await api(west, url, 'ssh/collect', live, 403)
    await api(west, url, 'ssh/detail', ref, 403)
    assert.deepEqual(await api(west, url, 'ssh/statuses'), [])
    await west.close()
    assert.deepEqual(errors, [])
    console.log('On-demand Linux samples, overlapping refresh, partial/timeout, isolation, revocation, replacement and changed pin passed')
  })
}
