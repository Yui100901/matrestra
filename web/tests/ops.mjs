import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { checkHostCommands } from './server-commands.mjs'
import { checkOnlineCommand } from './ops-online.mjs'
import { savedTargets } from './ops-targets.mjs'
import { compareFiles } from './ops-files.mjs'
import { api, assign, bootstrap, button, choose, enable, field, member, noOverflow, text } from './live.mjs'

const browser = await launch()
try {
  await withHost('dist-ops', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 820 } })
    const read = await browser.newPage()
    const errors = []
    page.setDefaultTimeout(15000)
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'services', 'logs', 'ops')
    const user = await member(admin, page, url, 'opsuser', '维护员')
    const viewer = await member(admin, read, url, 'opsread', '文件查看员')
    await assign(admin, url, user.id, '分批变更', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read', 'ops.read', 'ops.command', 'ops.file_write', 'ops.schedule'])
    await assign(admin, url, viewer.id, '只读文件', ['nodes.read', 'ops.read', 'ops.file_read'])
    await page.goto(url + '/console/ops')
    await text(page, '请先登记服务器，配置 SSH 接入并核验主机指纹，再创建运维方案。').waitFor()
    for (const label of ['常用方案', '计划记录', '执行历史']) {
      const [response] = await Promise.all([
        page.waitForResponse(r => r.url() === url + '/api/v1/ops' && r.request().method() === 'GET'),
        button(page, '刷新' + label).click(),
      ])
      assert.equal(response.status(), 200)
    }
    assert.equal(await button(page, '新建方案').count(), 0)
    await noOverflow(page)
    const definition = await api(page, url, 'nodes/types/publish', {
      definition: { name: '计算资源', kind: 'server', schema: { properties: [], events: [], actions: [] } },
    })
    const host = await api(page, url, 'nodes/save', { change: { action: 'create', name: '待核验', typeId: definition.id, version: 1,
      endpoints: [{ label: '主连接', host: '127.0.0.1', port: 22, transport: 'ssh', capabilities: [] }] } })
    const second = await api(page, url, 'nodes/save', { change: { action: 'create', name: '第二台', typeId: definition.id, version: 1,
      endpoints: [{ label: '主连接', host: '127.0.0.2', port: 22, transport: 'ssh', capabilities: [] }] } })
    await page.goto(url + '/console/ops')
    await button(page, '新建方案').click()
    await field(page, '方案名称').fill('首台验证')
    await choose(page, '运维主机', '待核验 · ' + host.id.slice(0, 6))
    await page.keyboard.press('Escape')
    await field(page, '各批数量').fill('1,2,2')
    assert.ok(await button(page, '预检执行').isDisabled())
    await choose(page, '运维主机', '第二台 · ' + second.id.slice(0, 6))
    await page.keyboard.press('Escape')
    await field(page, '各批数量').fill('1,1')
    const order = page.getByRole('group', { name: '派发顺序' })
    const ids = () => order.locator('code[title]').evaluateAll(c => c.map(el => el.title))
    assert.deepEqual(await ids(), [host.id, second.id])
    await button(order, '下移第 1 台').click()
    assert.deepEqual(await ids(), [second.id, host.id])
    await noOverflow(page)
    await choose(page, '操作类型', '写入文件')
    await field(page, '相对文件路径').fill('app/demo.conf')
    await field(page, '导入配置文件').setInputFiles({ name: 'demo.conf', mimeType: 'text/plain', buffer: Buffer.from('value=2') })
    await text(page, '已导入 demo.conf').waitFor()
    await field(page, '导入配置文件').setInputFiles({ name: 'bad', mimeType: 'application/octet-stream', buffer: Buffer.from([255, 0]) })
    await text(page, '无法读取，请选择 UTF-8 编码的文本文件。').waitFor()
    assert.equal(await field(page, '新文件内容').inputValue(), 'value=2')
    await button(page, '单批执行').click()
    assert.equal(await field(page, '各批数量').inputValue(), '2')
    await button(page, '逐台执行').click()
    assert.equal(await field(page, '各批数量').inputValue(), '1,1')
    await page.getByRole('switch', { name: '启用定时计划' }).click()
    await button(page, '周一至周五 09:00').click()
    assert.equal(await field(page, '五段 Cron').inputValue(), '0 9 * * 1-5')
    await choose(page, '漏跑策略', '合并补跑一次')
    await noOverflow(page)
    await text(page, '主机检查未通过').waitFor()
    assert.equal(await page.getByText(/缺少操作或 SSH 权限/).count(), 2)
    assert.ok(await button(page, '预检执行').isDisabled())
    await button(page, '移出清单').first().click()
    assert.deepEqual(await ids(), [host.id])
    assert.equal(await field(page, '新文件内容').inputValue(), 'value=2')
    // Finish the draft before changing the signed-in user's grants.
    // A permissions refresh may remount the console at any time afterwards.
    await button(page, '取消').click()
    await button(page, '新建方案').waitFor()
    // Invalid deep links must never open the first available result or
    // let one valid target hide a conflicting one.
    const calls = []
    page.on('request', r => { if (/\/ops\/(detail|plan-runs|apply|preview)$/.test(r.url())) calls.push(r.url()) })
    for (const query of ['?plan=a&plan=b', '?plan=a&run=b', '?run=a&run=a']) {
      await page.goto(url + '/console/ops' + query)
      await text(page, '无法定位方案或运行，请检查链接。').waitFor()
      await button(page, '显示全部方案').click()
      await button(page, '新建方案').waitFor()
      assert.equal(new URL(page.url()).search, '')
    }
    assert.deepEqual(calls, [])
    await assign(admin, url, user.id, '维护分组', ['nodes.read', 'nodes.manage', 'nodes.groups', 'ssh.read', 'ssh.use', 'ops.read', 'ops.configure'])
    await page.goto(url + '/console/ops?nodes=' + second.id + ',' + host.id + '&kind=command')
    await text(page, '主机检查未通过').waitFor()
    assert.equal(await page.getByText(/未配置 SSH 接入/).count(), 2)
    assert.deepEqual(await ids(), [second.id, host.id])
    assert.ok(await button(page, '预检执行').isDisabled())
    await button(page, '移出清单').first().click()
    assert.deepEqual(await ids(), [host.id])
    await button(page, '取消').click()
    await button(page, '新建方案').waitFor()
    assert.equal(new URL(page.url()).search, '')
    assert.deepEqual(calls, [])
    await page.goto(url + '/console/ops?settings=' + host.id)
    await button(page, '添加命令').click()
    await field(page, '命令标识').fill('clock')
    await field(page, '命令用途').fill('检查服务器时间')
    await field(page, '可执行文件').fill('/usr/bin/date')
    await button(page, '添加参数预设').click()
    await field(page, '预设标识').fill('utc')
    await field(page, '预设名称').fill('世界时')
    await field(page, '追加参数').fill('-u')
    await field(page, '文件根目录').fill('/tmp/../etc')
    assert.ok(await button(page, '保存运维策略').isDisabled())
    await field(page, '文件根目录').fill('/srv/work')
    await noOverflow(page)
    await button(page, '保存运维策略').click()
    assert.equal(await field(page, '当前登录密码').count(), 0)
    await button(page, '确认执行').click()
    await text(page, '策略已生效').waitFor()
    await page.goto(url + '/console/ops?nodes=' + host.id + '&kind=command')
    await text(page, '主机检查未通过').waitFor()
    await choose(page, '命令名称', 'clock')
    await choose(page, '命令参数', '世界时')
    await page.getByText(/未配置 SSH 接入/).waitFor()
    assert.ok(await button(page, '预检执行').isDisabled())
    await button(page, '取消').click()
    await button(page, '新建方案').waitFor()
    assert.deepEqual(calls, [])
    const device = await api(page, url, 'nodes/types/publish', {
      definition: { name: '演示设备', kind: 'device', schema: { properties: [], events: [], actions: [] } },
    })
    const lamp = await api(page, url, 'nodes/save', { change: { action: 'create', name: '控制灯', typeId: device.id, version: 1, endpoints: [] } })
    const group = { name: '混合分组', members: [lamp, host].map(({ id, revision }) => ({ id, revision, sceneRole: '' })) }
    const { token } = await api(page, url, 'nodes/groups/review', { group })
    await api(page, url, 'nodes/groups/save', { group, token })
    await page.goto(url + '/console/ops')
    await button(page, '新建方案').click()
    await button(page, '从分组生成').click()
    await choose(page, '来源分组', group.name)
    const [expanded] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith('/ops/expand')),
      button(page, '冻结当前成员').click(),
    ])
    assert.equal(expanded.status(), 200)
    const proposal = await expanded.json()
    assert.equal(proposal.targets.length, 0)
    assert.deepEqual(proposal.excluded.map(v => v.reason).sort(), ['not_server', 'unconfigured'])
    await page.getByText(/未配置 SSH 接入/).waitFor()
    await page.getByText(/非服务器节点/).waitFor()
    assert.ok(await button(page, '采用固定清单').isDisabled())
    await noOverflow(page)
    await button(page, '返回原清单').click()
    assert.ok(await button(page, '预检执行').isDisabled())
    let groupReads = 0
    read.on('request', r => { if (r.url().includes('nodes/groups') || r.url().includes('ops/expand')) groupReads++ })
    await read.goto(url + '/console/ops')
    await button(read, '新建方案').click()
    await text(read, '读取文件').waitFor()
    assert.equal(await field(read, '新文件内容').count(), 0)
    assert.equal(await field(read, '命令名称').count(), 0)
    assert.equal(await read.getByRole('switch', { name: '启用定时计划' }).count(), 0)
    assert.equal(await button(read, '从分组生成').count(), 0)
    assert.equal(groupReads, 0)
    await compareFiles(page, url, host, second)
    await savedTargets(page, read, url, host, second)
    assert.deepEqual(errors, [])
    console.log('Ops target selection, permissions, batch validation, denied preflight and narrow layout passed')
  }, run => run('setup-code'), 'ops')
  await checkHostCommands(browser)
  await checkOnlineCommand(browser)
} finally {
  await browser.close()
}
