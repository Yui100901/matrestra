import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'
import { launch } from './runtime.mjs'
import { assign, button, field, noOverflow, settledDialog, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'

const browser = await launch()
try {
  await withConnectedServer(browser, 'ssh', async ({ admin, page, host, user, url, call, target, change, config }) => {
    const id = target.nodeId
    const metrics = () => call('ssh/metrics', { id })
    await call('ssh/metrics', { id }, 403)
    const right = await assign(admin, url, user.id, '资源监控', ['nodes.read', 'ssh.read', 'ssh.collect'])
    const initial = await metrics()
    assert.equal(initial.settings.enabled, false)
    assert.equal(initial.points.length, 0)
    assert.equal((await host.control()).collections, 0)
    await page.goto(url + '/console/servers?server=' + id + '&tab=metrics')
    await button(page, '立即采集').click()
    await text(page, '/srv/build area').first().waitFor()
    await noOverflow(page)
    assert.equal((await metrics()).points[0].usage.cpu, 25)
    await button(page, '监控设置').click()
    const dialog = await settledDialog(page)
    await field(dialog, '定时采集与告警').click()
    await field(dialog, '连续超限次数').fill('1')
    await field(dialog, 'CPU告警值（%）').fill('20')
    assert.ok(await button(dialog, '保存设置').isDisabled())
    await field(dialog, 'CPU恢复值（%）').fill('15')
    await button(dialog, '保存设置').click()
    await dialog.waitFor({ state: 'hidden' })
    await call('ssh/metrics/settings', initial.settings, 409)
    let latest
    for (let i = 0; i < 65; i++) {
      latest = await metrics()
      if (latest.events.length) break
      await delay(250)
    }
    assert.equal(latest.events.length, 1)
    assert.equal(latest.events[0].triggered, 25)
    assert.equal(latest.points.length, 2)
    await button(page, '刷新数据').click()
    await page.getByText(/连续 1 次高于 20%/).waitFor()
    await noOverflow(page)
    await page.goto(url + '/console/servers?view=compare&nodes=' + id)
    await page.getByText(/Example OS 22.04/).first().waitFor()
    await noOverflow(page)
    const after = await call('ssh/metrics/settings', { ...latest.settings, enabled: false })
    assert.equal(after.events[0].closedAt > 0, true)
    assert.equal(after.events[0].recovered, undefined)
    assert.equal(after.events[0].limit.high, 20)
    await change('ssh', { ...target, action: 'configure', config: { ...config, user: 'replacement' } })
    const reset = await metrics()
    assert.equal(reset.points.length, 0)
    assert.equal(reset.events.length, 0)
    assert.equal(reset.canCollect, false)
    assert.equal(reset.settings.enabled, false)
    await call('ssh/metrics/settings', latest.settings, 409)
    assert.equal((await host.control()).collections, 2)
    assert.ok(right.id)
    console.log('Server monitor schedule, SSH pinning, charts, comparison, threshold event and revision fences passed')
  })
} finally { await browser.close() }
