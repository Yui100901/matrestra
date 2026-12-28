import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { acknowledge, api, assign, button, choose, enable, field, member, noOverflow, settledDialog } from './live.mjs'
import { withHost } from './runtime.mjs'
import { authenticatorCode } from './totp.mjs'

export async function directOps(page, label) {
  await page.getByText('主机检查通过', { exact: true }).waitFor()
  const calls = []
  const observe = req => {
    const path = new URL(req.url()).pathname
    if (/\/(authenticator|confirmations|login)(\/|$)/.test(path) || /"(password|proof|code)"\s*:/.test(req.postData() || '')) calls.push('proof')
    if (/\/ops\/(preview|review|apply)$/.test(path)) calls.push(path.split('/').pop())
  }
  page.on('request', observe)
  try {
    const [p, r] = await Promise.all([
      page.waitForResponse('**/api/v1/ops/preview'),
      page.waitForResponse('**/api/v1/ops/apply'),
      button(page, label).evaluate(b => { b.click(); b.click() }),
    ])
    assert.equal(p.status(), 200)
    assert.equal(r.status(), 200)
    assert.deepEqual(calls, ['preview', 'apply'])
    const preview = await p.json()
    assert.equal(preview.requiresConfirmation, false)
    assert.equal(preview.requiresProof, false)
    assert.deepEqual(r.request().postDataJSON(), { id: preview.id })
    if (preview.action === 'run' || !preview.definition.id) assert.match(p.request().postDataJSON().requestId, /^[0-9a-f-]{36}$/)
    assert.equal(await page.getByRole('dialog').count(), 0)
    return { preview, receipt: await r.json() }
  } finally { page.off('request', observe) }
}

async function start(page, url, name, node) {
  await page.goto(url + '/console/ops')
  await button(page, '新建方案').click()
  await field(page, '方案名称').fill(name)
  await choose(page, '运维主机', node.name + ' · ' + node.id.slice(0, 6))
  await page.keyboard.press('Escape')
}

async function lostResponse(page, url, node) {
  await start(page, url, '回执丢失', node)
  const save = button(page, '保存方案')
  await page.route('**/api/v1/ops/apply', async route => {
    const inserted = await route.fetch()
    assert.equal(inserted.status(), 200)
    await route.abort('connectionreset')
  }, { times: 1 })
  await save.click()
  await page.getByText(/连接失败/).waitFor()
  const [retry] = await Promise.all([page.waitForResponse('**/api/v1/ops/preview'), save.click()])
  assert.equal(retry.status(), 409)
  assert.equal((await api(page, url, 'ops')).plans.filter(v => v.definition.name === '回执丢失').length, 1)
  await button(page, '取消').click()
}

async function completed(page, url, runId) {
  for (let i = 0; i < 80; i++) {
    const d = await api(page, url, 'ops/detail', { id: runId })
    if (d.summary.status !== 'running') {
      assert.equal(d.summary.status, 'success')
      assert.equal(d.results[0].attempt, 1)
      return d.results[0].output
    }
    await delay(250)
  }
  assert.fail('run timed out')
}

async function serviceHost(page, url, node, label) {
  const policy = await api(page, url, 'services/apply', { policy: {
    name: label + '连通性', owner: '运维', intervalSeconds: 60, failures: 2, enabled: false,
    addresses: [{ source: 'ssh', label: '手动探测', target: node.id, timeoutMs: 2000 }],
  } })
  assert.ok(policy.addresses[0].sourceRevision > 0)
  const open = page.getByRole('link', { name: '查看服务器', exact: true })
  await page.goto(url + '/console/services?service=' + policy.id)
  await open.click()
  await button(page, '返回服务监控').waitFor()
  assert.equal(new URL(page.url()).pathname, '/console/servers')
  assert.equal(new URL(page.url()).searchParams.get('server'), node.id)
  await button(page, '返回服务监控').click()
  await open.waitFor()
  assert.equal(new URL(page.url()).searchParams.get('service'), policy.id)
  await noOverflow(page)
}

async function routine(page, url, node, name) {
  await start(page, url, name, node)
  const before = await api(page, url, 'ops')
  const { receipt: { planId } } = await directOps(page, '保存方案')
  assert.ok(planId)
  await page.getByText('当前没有可见的批次。保存手动方案不会自动执行。', { exact: true }).waitFor()
  assert.equal(new URL(page.url()).searchParams.get('plan'), planId)
  await noOverflow(page)
  const current = async () => (await api(page, url, 'ops')).plans.find(p => p.definition.id === planId)
  const open = async () => {
    await page.goto(url + '/console/ops?plan=' + planId)
    await button(page, '编辑与执行').click()
  }
  assert.equal((await current()).nextAt, 0)
  await button(page, '编辑与执行').click()
  await field(page, '方案名称').fill(name + '修改')
  await directOps(page, '保存方案')
  assert.equal((await current()).definition.revision, 2)
  const after = await api(page, url, 'ops')
  assert.equal(after.plans.length, before.plans.length + 1)
  assert.equal(after.runs.length, before.runs.length)
  await open()
  const toggle = page.getByRole('switch', { name: '启用定时计划' })
  await toggle.click()
  await field(page, '五段 Cron').fill('0 ' + ((new Date().getUTCHours() + 4) % 24) + ' * * *')
  await field(page, '时区').fill('UTC')
  await button(page, '保存并启用定时计划').click()
  const dialog = await settledDialog(page)
  await dialog.getByText(/保存后定时执行/).waitFor()
  await dialog.getByText(/查询运行时间与负载/).waitFor()
  await dialog.getByText(/SSH 用户 ci/).waitFor()
  await noOverflow(page)
  await button(dialog, '取消').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal((await current()).nextAt, 0)
  await button(page, '保存并启用定时计划').click()
  await acknowledge(page, '/ops/review')
  assert.ok((await current()).nextAt > 0)
  await open()
  await choose(page, '漏跑策略', '合并补跑一次')
  await button(page, '更新定时计划').click()
  await dialog.getByText(/原定时计划.*记录并跳过/).waitFor()
  await acknowledge(page, '/ops/review')
  assert.equal((await current()).definition.missed, 'once')
  await open()
  await toggle.click()
  await button(page, '保存并停用定时计划').click()
  await dialog.getByText(/原定时计划.*合并补跑一次/).waitFor()
  await acknowledge(page, '/ops/review')
  assert.equal((await current()).nextAt, 0)
  assert.equal((await api(page, url, 'ops')).runs.length, before.runs.length)
  await open()
  await choose(page, '操作类型', '读取文件')
  await field(page, '相对文件路径').fill('pilot.conf')
  const { receipt: { runId } } = await directOps(page, '立即读取')
  assert.equal(await completed(page, url, runId), 'mode=pilot\n')
  assert.equal((await current()).definition.kind, 'command')
  await open()
  await choose(page, '命令名称', 'kernel')
  await button(page, '预检执行').click()
  await dialog.getByText(/查询内核名称与版本/).waitFor()
  const [submitted] = await Promise.all([page.waitForResponse('**/api/v1/ops/apply'), acknowledge(page, '/ops/review')])
  assert.equal(submitted.status(), 200)
  assert.match(await completed(page, url, (await submitted.json()).runId), /^Linux /)
  assert.equal((await current()).definition.command, 'uptime')
  assert.equal((await api(page, url, 'ops')).runs.length, before.runs.length + 2)
}

// Reuse only the synthetic SSH host created by pilot-ops. Start with a new
// database to test the real installation administrator and a scoped member.
export async function manualOps(browser, host, tag, enrollment) {
  await withHost('dist-' + tag, async (url, _, runtime) => {
    const root = await browser.newPage()
    const user = await browser.newPage({ viewport: { width: 320, height: 850 } })
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(root, url, 'login', { space: 'default', handle: 'root', password })
    await api(root, url, 'me/password/skip', {})
    await enable(root, url, 'catalog', 'nodes', 'vault', 'ssh', 'services', 'logs', 'ops')
    const actor = await member(root, user, url, 'opsmember', '模拟维护员', 'default')
    await assign(root, url, actor.id, '维护排班', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read', 'nodes.manage',
      'ssh.read', 'ssh.manage', 'ssh.use', 'ssh.observe', 'ssh.trust', 'vault.use', 'vault.manage',
      'services.read', 'services.create', 'ssh.probe', 'ops.read', 'ops.command', 'ops.file_read', 'ops.schedule'])
    const errors = []
    for (const [page, login, label] of [[user, actor.password, '普通成员'], [root, password, '安装管理员']]) {
      page.setDefaultTimeout(25000)
      page.on('pageerror', e => errors.push(e.name))
      const { member } = await api(page, url, 'me')
      assert.equal(member.installationRoot, page === root)
      const { register } = await enrollment(page, url, { id: member.id, password: login }, label)
      const name = label + '主机'
      const node = { name, id: await register(name, host) }
      await serviceHost(page, url, node, label)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      // The first GET can contend with background jobs after changing pages.
      // Recover without reloading, and still submit the saved plan exactly once.
      let busyRead = 0
      await page.route('**/api/v1/ops', route => {
        assert.equal(route.request().method(), 'GET')
        busyRead++
        return route.fulfill({ status: 503, json: { code: 'storage_busy', requestId: 'simulated-busy' } })
      }, { times: 1 })
      await routine(page, url, node, label)
      assert.equal(busyRead, 1)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      await routine(page, url, node, label + '已绑定')
      await lostResponse(page, url, node)
      await page.close()
    }
    assert.deepEqual(errors, [])
    console.log('Manual plans, scheduled changes, cancellation, reads and lost responses for member and root with and without MFA passed')
  }, undefined, tag)
}
