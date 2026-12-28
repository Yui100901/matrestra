import assert from 'node:assert/strict'
import { assign, button, choose, field, noOverflow, settledDialog, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'
import { checkBroadcast } from './ops-broadcast.mjs'
import { checkOpsTiming } from './ops-timing.mjs'

export async function checkOnlineCommand(browser) {
  await withConnectedServer(browser, 'ops', async context => {
    const { admin, page, host, user, url, call, target } = context
    const id = target.nodeId
    await assign(admin, url, user.id, '配置与执行命令', ['nodes.read', 'ops.read', 'ops.configure', 'ops.command', 'ops.schedule', 'ssh.read', 'ssh.use', 'ssh.collect'])
    const { policy } = await call('ops/settings', { id })
    policy.root = '/srv/ops'
    policy.commands.push({ id: 'clock', description: '时间', args: ['/usr/bin/date'], timeoutSeconds: 3,
      presets: [{ id: 'utc', label: '世界时', args: ['-u'] }] })
    const { token } = await call('ops/settings/review', policy)
    await call('ops/settings/apply', { policy, token })
    await page.goto(url + '/console/servers?server=' + id + '&tab=metrics')
    await button(page, '立即采集').click()
    await text(page, '/srv/build area').first().waitFor()
    await button(page, '查看目录归属').click()
    await text(page, '/srv/ops').waitFor()
    await noOverflow(page)
    await page.goto(url + '/console/servers?server=' + id + '&tab=ops')
    await field(page, '已授权命令').waitFor()
    await noOverflow(page)
    await page.getByRole('link', { name: '执行运维命令', exact: true }).and(page.locator('a[href*="nodes="]')).click()
    await text(page, '主机检查通过').waitFor()
    await choose(page, '命令名称', 'clock')
    await choose(page, '命令参数', '世界时')
    await text(page, '主机检查通过').waitFor()
    const planName = await field(page, '方案名称').inputValue()
    await button(page, '保存方案').click()
    await button(page, '复制为手动方案').click()
    assert.ok((await field(page, '方案名称').inputValue()).endsWith(' 副本'))
    await text(page, '从常用方案或标签选取目标').click()
    await choose(page, '复用方案目标', planName + ' · 1 台')
    await button(page, '替换当前清单（1）').click()
    await text(page, '主机检查通过').waitFor()
    await button(page, '取消').click()
    await button(page, '编辑与执行').click()
    await text(page, '主机检查通过').waitFor()
    await button(page, '预检执行').click()
    const dialog = await settledDialog(page)
    assert.equal((await host.control()).commands, 0)
    assert.equal(await field(dialog, '当前登录密码').count(), 0)
    await button(dialog, '确认执行').click()
    const receipt = page.getByRole('region', { name: '逐台结果' })
    await receipt.getByText(/2026-12-26 UTC/).waitFor()
    await text(receipt, '已完成 1 / 1 台').waitFor()
    assert.equal(await button(receipt, '复制标准输出').count(), 1)
    assert.equal(await button(receipt, '复制错误输出').count(), 1)
    assert.equal((await host.control()).commands, 1)
    await noOverflow(page)
    await page.reload()
    await receipt.getByText(/2026-12-26 UTC/).waitFor()
    assert.equal((await host.control()).commands, 1)
    console.log('Online command policy, saved plan, preset, batch dispatch and redacted terminal receipts passed')
    await checkOpsTiming(context)
    await checkBroadcast(context)
  }, ['services', 'logs', 'ops'])
}
