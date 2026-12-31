// Real browser, foreground binary and isolated HTTPS listener. Never print
// credentials, raw child output or registration requests on failures.
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, button, check, enable, field, member, noOverflow, text, verify } from './live.mjs'

const metrics = process.argv[2] === 'sensors'
const tag = metrics ? 'sensors' : 'resources'
const browser = await launch()
try {
  await withHost('dist-' + tag, async (url, code, { root, origin }) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    const reader = await browser.newPage({ viewport: { width: 320, height: 850 } })
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'identity', 'https', ...(metrics ? ['telemetry'] : []))
    const actor = await member(admin, page, url, 'operator')
    const viewer = await member(admin, reader, url, 'viewer')
    await assign(admin, url, actor.id, '服务器登记', ['nodes.read', 'nodes.types', 'nodes.create', 'identity.read', 'identity.enroll', 'identity.revoke', ...(metrics ? ['telemetry.read'] : [])])
    await assign(admin, url, viewer.id, '只读', ['nodes.read', 'identity.read'])
    await page.goto(url + '/console/servers')
    await page.getByRole('button', { name: /接入服务器$/ }).click()
    await field(page, '服务器名称').fill('仅出站主机')
    await check(page, '保存后接入节点代理（可留空 SSH 地址）').check()
    if (metrics) await check(page, '使用服务器 v2，允许代理只读采集（需主动开启）').check()
    await button(page, '保存服务器').click()
    await text(page, '节点代理 · 未登记').waitFor()
    const detail = page.url()
    const server = new URL(detail).searchParams.get('server')
    assert.ok(server && new URL(detail).searchParams.get('tab') === 'agent')
    const [asset] = await api(page, url, 'nodes/servers')
    assert.equal(asset.id, server)
    assert.equal(asset.endpoints.length, 0)
    await reader.goto(detail)
    await text(reader, '签发注册码需要这台服务器的接入登记权限。').waitFor()
    await noOverflow(reader)
    const entry = p => p.getByRole('link', { name: '核对身份与接入操作' })
    await entry(reader).click()
    await text(reader, '会话代次').waitFor()
    assert.equal(await button(reader, '签发注册码').count(), 0)

    const bin = join(root, 'matrestra-node')
    execFileSync('go', ['build', '-o', bin, './cmd/matrestra-node'], { cwd: '..' })
    const state = ['--state', join(root, 'state')]
    const init = execFileSync(bin, ['init', ...state, '--origin', origin, '--ca', join(root, 'server.pem')], { encoding: 'utf8' })
    const pub = init.split(/\s+/)[1]
    await entry(page).click()
    await button(page, '签发注册码').click()
    await field(page, '设备公钥').fill(pub)
    await button(page, '预览接入影响').click()
    const dialog = await verify(page, actor.password)
    await text(dialog, init.trim().split(/\s+/).at(-1)).waitFor()
    await button(dialog, '确认执行').click()
    const receipt = page.getByLabel('注册码内容')
    const secret = await receipt.innerText()
    const command = await page.getByRole('dialog').locator('code').filter({ hasText: 'matrestra-node enroll' }).innerText()
    assert.ok(!command.includes(secret) && command.includes('--type builtin.server'))
    await button(page, '已保存并关闭').click()
    await receipt.waitFor({ state: 'detached' })
    const retained = await page.evaluate(() => JSON.stringify([location.href, localStorage, sessionStorage, document.documentElement.outerHTML]))
    assert.ok(!retained.includes(secret) && !retained.includes(pub), 'credentials persisted')
    await page.getByRole('link', { name: '查看节点代理' }).click()
    await text(page, '节点代理 · 待设备证明').waitFor()
    execFileSync(bin, ['enroll', ...state, ...command.split(' ').slice(4)], { input: secret, stdio: 'pipe' })
    let last = 0
    for (let i = 0; i < 2; i++) {
      const proc = spawn(bin, ['run', ...state, ...(metrics && i ? ['--metrics'] : [])], { stdio: ['ignore', 'pipe', 'ignore'] })
      const exit = once(proc, 'exit')
      try {
        await Promise.race([once(proc.stdout, 'data'), exit.then(() => { throw new Error('agent exited before connection') })])
        await button(page, '刷新接入').click()
        await text(page, '节点代理 · 在线').waitFor()
        await text(page, 'HTTPS · 节点代理').waitFor()
        const [d] = await api(page, url, 'devices')
        assert.ok(d.generation > last && d.node.id === server && d.agentLastSeen > 0)
        last = d.generation
        if (metrics && i === 0) await text(page, '代理采集 · 本次连接未开启采集').waitFor()
        if (metrics && i === 1) {
          assert.ok(d.agentMetrics)
          for (let poll = 0; poll < 50; poll++) {
            const data = await api(page, url, 'telemetry/read', { id: server })
            if (data.properties.some(v => v.field.key === 'disk_status' && v.actual?.generation === last)) break
            await new Promise(resolve => setTimeout(resolve, 100))
          }
          await button(page, '刷新读数').click()
          await text(page, '代理采集 · 已收到本次连接的有效样本').waitFor()
          await text(page, '系统盘').waitFor()
          await page.setViewportSize({ width: 320, height: 850 })
          await noOverflow(page)
          await page.setViewportSize({ width: 1366, height: 900 })
          await reader.goto(detail)
          await text(reader, '代理采集 · 需要本节点的属性读取权限或启用观测模块').waitFor()
          await api(reader, url, 'telemetry/read', { id: server }, 403)
        }
        if (i === 1) {
          await entry(page).click()
          await button(page, '撤销身份').click()
          await acknowledge(page, '/devices/review')
          await page.goto(detail)
          await text(page, '节点代理 · 已撤销').waitFor()
        }
      } finally {
        proc.kill('SIGTERM')
        await exit
      }
      if (!i) {
        await button(page, '刷新接入').click()
        await text(page, '节点代理 · 已断开').waitFor()
      }
    }
    await page.goto(url + '/console/servers')
    await text(page, '节点代理 · 已撤销').waitFor()
    await button(page, '表格').click()
    await text(page, '节点代理 · 已撤销').waitFor()
    assert.equal((await api(page, url, 'nodes/servers')).length, 1)
    assert.deepEqual(errors, [])
    console.log('Server enrollment, protected receipt, read-only access, HTTPS restart and revocation passed')
  }, run => run('setup-code'), tag, { devices: true })
} finally {
  await browser.close()
}
