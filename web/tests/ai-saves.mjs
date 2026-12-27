import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { withHost } from './runtime.mjs'
import { api, assign, button, check, choose, enable, field, member, noOverflow, text } from './live.mjs'
import { authenticatorCode } from './totp.mjs'

async function setup(page, manager, password, url, name) {
  const draft = {
    nodes: [
      { id: 'start', type: 'engine.start', version: 1, sources: ['MANUAL'], x: 0, y: 0 },
      { id: 'end', type: 'engine.end', version: 1, sources: [], x: 200, y: 0 },
    ], edges: [{ from: 'start', to: 'end' }],
  }
  const { member } = await api(page, url, 'me')
  const { id, revision } = await api(page, url, 'engine/save', { name, draft })
  const { plan } = await api(page, url, 'engine/preview', { id, revision, name, draft })
  await api(page, url, 'engine/publish', { id, revision, digest: plan.digest })
  const graph = await api(page, url, 'engine/detail', { id })
  const base = { memberId: member.id, memberRevision: member.revision, revision: 0, enabled: true }
  const change = { policy: { ...base, graphId: id, tool: 'graph.save_draft' }, targetRevision: graph.revision }
  const { token } = await api(manager, url, 'ai/tools/review', change)
  await api(manager, url, 'ai/tools/apply', { ...change, token })
  const target = { id, revision: graph.revision, tool: 'run_execution_flow', option: 'start' }
  const policy = { ...base, target }
  const proof = await api(manager, url, 'ai/controls/policy/review', { policy, proof: { password } })
  const grant = await api(manager, url, 'ai/controls/policy/apply', { policy, token: proof.token })
  return { graph, grant }
}

async function routine(page, url, graph) {
  const before = await api(page, url, 'ai/models')
  const unexpected = []
  const submissions = []
  const monitor = request => {
    const path = new URL(request.url()).pathname
    if (!path.startsWith('/api/v1/')) return
    if (/\/(login|authenticator|password|confirmations|review|preview|apply|vault)\b/.test(path) ||
      /"(proof|password|token|code)"\s*:/.test(request.postData() ?? '')) unexpected.push(path)
    if (/\/(submit|propose)$/.test(path)) submissions.push(path)
  }
  page.on('request', monitor)
  await page.goto(url + '/console/ai?section=models')
  await button(page, '调整顺序').click()
  await button(page, '选用 east').click()
  await button(page, '暂存并返回列表').click()
  await text(page, '有一份暂存草稿').waitFor()
  assert.equal(await page.locator('[role=dialog],input[type=password],input[autocomplete=one-time-code]').count(), 0)
  await button(page, '核对并继续编辑').click()
  await button(page, '移除 east').waitFor()
  await button(page, '取消').click()
  assert.deepEqual(await api(page, url, 'ai/models'), before)
  await button(page, '问答与草稿').click()
  await check(page, '生成执行图草稿').check()
  await page.getByText(/生成方式与目标图/).click()
  await choose(page, '核对目标图', graph.name + ' · 修订 ' + graph.revision)
  await field(page, '本轮问题').fill('并行等待，汇合后结束')
  await button(page, '生成并检查').click()
  for (const [label, path, state] of [
    ['提交保存提案', '/ai/proposals/submit', '保存命令未发出'],
    ['提交独立复核', '/ai/controls/propose', '等待独立复核'],
  ]) {
    const send = button(page, label)
    await send.waitFor()
    const [response] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith(path)),
      send.evaluate(el => { el.click(); el.click() }),
    ])
    assert.equal(response.status(), 200)
    assert.equal((await response.json()).state, 'pending')
    await text(page, state).waitFor()
    assert.equal(await page.getByRole('dialog').count(), 0)
  }
  await noOverflow(page)
  page.off('request', monitor)
  assert.deepEqual(unexpected, [])
  assert.deepEqual(submissions, ['/api/v1/ai/proposals/submit', '/api/v1/ai/controls/propose'])
  assert.deepEqual(await api(page, url, 'engine/detail', { id: graph.id }), graph)
  assert.deepEqual(await api(page, url, 'engine/history', { id: graph.id }), [])
  assert.deepEqual(await api(page, url, 'ai/models'), before)
}

export async function checkSaves(browser, models) {
  await withHost('dist-ai', async (url, _, runtime) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 830 } })
    const manager = await browser.newPage()
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await api(admin, url, 'me/password/skip', {})
    await enable(admin, url, 'vault', 'engine', 'ai')
    const author = await member(admin, editor, url, 'editor', '图编辑者', 'default')
    const operator = await member(admin, manager, url, 'manager', '策略配置人', 'default')
    await assign(admin, url, author.id, '图编辑', ['ai.use', 'ai.manage', 'ai.propose', 'ai.request', 'engine.read',
      'engine.create', 'engine.edit', 'engine.publish', 'engine.run'])
    await assign(admin, url, operator.id, '配置策略', ['ai.use', 'ai.tools', 'ai.configure', 'engine.read'])
    for (const [page, login, label] of [[editor, author.password, '成员'], [admin, password, '管理员']]) {
      page.setDefaultTimeout(15000)
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === admin)
      for (const bound of [false, true]) {
        if (bound) {
          const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
          await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
        }
        assert.equal((await api(page, url, 'me/authenticator')).enabled, bound)
        const { graph, grant } = await setup(page, manager, operator.password, url, label + (bound ? '已绑定' : '未绑定'))
        await routine(page, url, graph)
        const policy = { ...grant.policy, enabled: false }
        const { token } = await api(manager, url, 'ai/controls/policy/review', { policy })
        await api(manager, url, 'ai/controls/policy/apply', { policy, token })
        if (bound) {
          const { order } = await api(page, url, 'ai/models')
          await api(page, url, 'ai/models/review', { order: { ...order, ids: ['east'] }, proof: { password: login } }, 403)
        }
      }
    }
    const { order } = await api(admin, url, 'ai/models')
    order.budgetMs = 5000
    const { token } = await api(admin, url, 'ai/models/review', { order })
    const other = await api(admin, url, 'spaces', { name: '另一空间', slug: 'west' })
    await api(admin, url, 'me/switch', { id: other.id })
    await api(admin, url, 'ai/models/apply', { order, token }, 403)
    assert.equal((await api(admin, url, 'ai/models')).order.revision, 0)
    for (const page of [editor, manager, admin]) await page.close()
    console.log('AI model drafts and direct proposals passed for members and installation root with and without MFA')
  }, undefined, 'ai', { agent: { node: process.execPath, models } })
}
